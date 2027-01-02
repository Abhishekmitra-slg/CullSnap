package cli

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/command"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// callLimit is how long one command may take.
const callLimit = 2 * time.Minute

const requestsTool = "requests_status"

// askEvery is how often `requests wait` asks. A test shortens it.
var askEvery = 20 * time.Second

// answer is what a command sends back.
type answer struct {
	out, errors string
	files       []file
	code        int
}

type file struct {
	name    string
	content []byte
}

// Serve answers the command of one connection: it takes the input, runs the
// call and sends what came of it. A program that leaves ends the call.
func Serve(ctx context.Context, conn io.ReadWriter, hello *pipe.Hello, list *actions.List, scope actions.Scope) {
	serve(ctx, conn, hello, func(ctx context.Context, tool string, raw []byte) (actions.Reply, error) {
		return list.Invoke(ctx, scope, tool, raw)
	})
}

// invoker runs one tool for the connection.
type invoker func(ctx context.Context, tool string, raw []byte) (actions.Reply, error)

func serve(ctx context.Context, conn io.ReadWriter, hello *pipe.Hello, invoke invoker) {
	input, err := receive(conn)
	if err != nil {
		logger.Log.Debug("cli: the command's input did not arrive", slog.Any("error", err))
		return
	}
	line, lineErr := read(hello.Args, hello.Dir, input)
	limit := callLimit
	if lineErr == nil {
		limit += line.wait
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// Nothing more is sent, so a read that ends means the program has left.
	go func() {
		_, _ = io.Copy(io.Discard, conn)
		cancel()
	}()
	done := make(chan answer, 1)
	// Invoke turns a panic of a handler into an error. A handler that does not
	// heed ctx is left behind.
	go func() {
		if lineErr != nil {
			done <- failed(lineErr)
			return
		}
		done <- run(ctx, hello, line, invoke)
	}()
	var got answer
	select {
	case got = <-done:
	case <-ctx.Done():
		got = failed(actions.Errorf(actions.CodeFailed, "CullSnap could not do this in time"))
	}
	if err := send(conn, got); err != nil {
		logger.Log.Debug("cli: the program left before the answer", slog.Any("error", err))
	}
}

func receive(conn io.Reader) ([]byte, error) {
	var input []byte
	for {
		kind, data, err := pipe.ReadFrame(conn, pipe.MaxInput)
		switch {
		case err != nil:
			return nil, err
		case kind == pipe.FrameEnd:
			return input, nil
		case kind != pipe.FrameInput || len(input)+len(data) > pipe.MaxInput:
			return nil, errors.New("this is no input of a command")
		}
		input = append(input, data...)
	}
}

func send(conn io.Writer, got answer) error {
	if got.out != "" {
		if err := pipe.WriteFrame(conn, pipe.FrameOutput, []byte(got.out)); err != nil {
			return err
		}
	}
	for _, f := range got.files {
		if err := pipe.WriteFrame(conn, pipe.FrameFile, pipe.FileFrame(f.name, f.content)); err != nil {
			return err
		}
	}
	if got.errors != "" {
		if err := pipe.WriteFrame(conn, pipe.FrameError, []byte(got.errors)); err != nil {
			return err
		}
	}
	return pipe.WriteFrame(conn, pipe.FrameExit, []byte{byte(got.code)})
}

// failed is the answer to a call that could not be made.
func failed(err error) answer {
	code := pipe.ExitFailed
	var known *actions.Error
	if errors.As(err, &known) {
		switch known.Code {
		case actions.CodeInvalid:
			code = pipe.ExitUsage
		case actions.CodeRefused:
			code = pipe.ExitNotConnected
		}
	}
	return answer{errors: "cullsnap: " + safe(err.Error()) + "\n", code: code}
}

func run(ctx context.Context, hello *pipe.Hello, c call, invoke invoker) answer {
	if c.command == nil {
		return answer{out: overview()}
	}
	if c.help {
		if c.wait > 0 {
			return answer{out: waitHelp}
		}
		return answer{out: help(c.command)}
	}
	raw, err := json.Marshal(c.params)
	if err != nil {
		return failed(fmt.Errorf("failed to write the parameters: %w", err))
	}
	reply, err := ask(ctx, c, raw, invoke)
	if err != nil {
		return failed(err)
	}
	var got answer
	switch {
	case c.json && hello.TTY:
		got.out = string(escaped(reply.JSON)) + "\n"
	case c.json:
		got.out = string(reply.JSON) + "\n"
	default:
		written, err := text(reply.JSON)
		if err != nil {
			return failed(err)
		}
		if hello.TTY {
			written = cut(written, hello.Width)
		}
		got.out = written
	}
	if c.command.Tool == requestsTool {
		got.code = outcome(reply.JSON)
	}
	if len(reply.Images) > 0 && c.to != "" {
		got.files = pictures(reply)
	}
	return got
}

// ask runs the tool, and for `requests wait` again and again until the person
// has answered or the time is up. The app answers a second waiting call at
// once, so the pause is kept here.
func ask(ctx context.Context, c call, raw []byte, invoke invoker) (actions.Reply, error) {
	end := time.Now().Add(c.wait)
	for {
		asked := time.Now()
		reply, err := invoke(ctx, c.command.Tool, raw)
		if err != nil || c.wait == 0 || outcome(reply.JSON) != pipe.ExitWaiting || !time.Now().Before(end) {
			return reply, err
		}
		select {
		case <-ctx.Done():
			return reply, nil
		case <-time.After(min(askEvery-time.Since(asked), time.Until(end))):
		}
	}
}

const waitHelp = "cullsnap requests wait [request...]\n\n" +
	"Waits until the person has answered a request. Ends with 0 if it is done, 5 if\n" +
	"it still waits when the time is up and 6 if the person said no.\n\n" +
	"  --timeout      how long to wait, 10m without; asking once takes up to 20s\n" +
	"  --json         the answer as JSON\n"

// outcome is the exit code for the state of a request.
func outcome(data []byte) int {
	var request struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(data, &request) != nil {
		return pipe.ExitFailed
	}
	switch request.Status {
	case actions.RequestWaiting:
		return pipe.ExitWaiting
	case actions.RequestDeclined:
		return pipe.ExitDeclined
	}
	return pipe.ExitDone
}

// pictures names the pictures of a reply after the ids of their photos.
func pictures(reply actions.Reply) []file {
	var named struct {
		ID     string `json:"id"`
		Photos []struct {
			ID string `json:"id"`
		} `json:"photos"`
	}
	if err := json.Unmarshal(reply.JSON, &named); err != nil {
		logger.Log.Warn("cli: the pictures of an answer have no names", slog.Any("error", err))
	}
	files := make([]file, len(reply.Images))
	for i, image := range reply.Images {
		name := fmt.Sprintf("picture-%d", i+1)
		switch {
		case named.ID != "": // the faces of one photo
			name = fmt.Sprintf("%s-face-%d", named.ID, i+1)
		case i < len(named.Photos):
			name = named.Photos[i].ID
		}
		files[i] = file{name + ".jpg", image.Data}
	}
	return files
}

func overview() string {
	var b strings.Builder
	all := Commands()
	longest := 0
	for i := range all {
		longest = max(longest, len(strings.Join(all[i].Words, " ")))
	}
	for i := range all {
		_, _ = fmt.Fprintf(&b, "  %-*s  %s\n", longest, strings.Join(all[i].Words, " "), all[i].Title)
	}
	_, _ = fmt.Fprintf(&b, "  %-*s  %s\n", longest, strings.Join(waitWords, " "), "Wait until the person has answered")
	b.WriteString("\n`cullsnap <command> --help` says what a command takes.\n")
	return b.String()
}

func help(c *command.Command) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "cullsnap %s", strings.Join(c.Words, " "))
	if c.Args != nil {
		_, _ = fmt.Fprintf(&b, " [%s...]", cmp.Or(c.Args.Item, strings.TrimSuffix(c.Args.Field, "s")))
	}
	_, _ = fmt.Fprintf(&b, "\n\n%s\n", c.Help)
	if c.Args != nil {
		_, _ = fmt.Fprintf(&b, "\nArguments: %s; \"-\" reads one a line from standard input.\n", c.Args.Help)
		b.WriteString("After -- every word is an argument, also one that starts with a dash.\n")
		if c.Args.Paths {
			b.WriteString("A path that is not absolute starts in the folder you are in.\n")
		}
	}
	b.WriteString("\n")
	for _, f := range slices.Concat(c.Flags, c.Each) {
		var how string
		if f.Required {
			how = " (needed)"
		}
		if f.Many {
			how += " (repeat the flag for more than one)"
		}
		_, _ = fmt.Fprintf(&b, "  --%-12s %s%s\n", f.Name, f.Help, how)
	}
	b.WriteString("  --folder       the folder to work on, instead of the one CullSnap shows\n" +
		"  --json         the answer as JSON\n" +
		"  --input -      the parameters as JSON from standard input\n")
	if c.Pictures {
		b.WriteString("  --to           the folder to save the pictures into; nothing is replaced\n")
	}
	return b.String()
}
