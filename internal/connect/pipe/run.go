package pipe

import (
	"bufio"
	"cullsnap/internal/paths"
	"cullsnap/internal/reread"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The exit codes of `cullsnap`.
const (
	ExitDone         = 0
	ExitFailed       = 1
	ExitUsage        = 2
	ExitNotRunning   = 3
	ExitNotConnected = 4
	ExitWaiting      = 5 // for the person
	ExitDeclined     = 6 // the person said no
)

const (
	// answerLimit is how long the app has to answer the greeting.
	answerLimit = 10 * time.Second
)

// Tests replace these.
var (
	samePeer = SamePeer
	// lastAnswers is how long answers are waited for once the input has ended.
	lastAnswers = 10 * time.Second
)

type failure struct {
	code int
	text string
}

func (f failure) Error() string { return f.text }

func notRunning() error {
	return failure{ExitNotRunning, "CullSnap is not running. Start it and try again."}
}

// Main runs the pipe if the arguments are `mcp --connection <id>`, or if the
// program was started as `cullsnap` with arguments, and then reports the exit
// code of the program. Call it before anything else in main, so that such a
// start never opens a window, the database or the log.
func Main(args []string, version string) (code int, ran bool) {
	_, asked := mcpArguments(args)
	// The link counts only with the switch, so that until the commands are there
	// a link somebody made still opens the window. Without arguments it always
	// does: a desktop's menu may start the app through such a link.
	if !asked && (os.Getenv(Switch) != "1" || len(args) < 2 || !calledAsCommand(args)) {
		return 0, false
	}
	return Program(args, version), true
}

// Program runs `cullsnap` with args, its own name first, and returns the exit
// code.
func Program(args []string, version string) int {
	layout, err := paths.Resolve()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "cullsnap:", err)
		return ExitFailed
	}
	if id, asked := mcpArguments(args); asked {
		return Run(layout.Config, id, os.Stdin, os.Stdout, os.Stderr)
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "" // relative paths are then refused by the app
	}
	return Command(layout.Config, version, args[min(1, len(args)):], terminal(cwd), os.Stdin, os.Stdout, os.Stderr)
}

// calledAsCommand reports whether the program was started through a link named
// exactly cullsnap. Both are asked for: a Linux package may well name the app
// itself cullsnap, and that one must open the window.
func calledAsCommand(args []string) bool {
	if len(args) == 0 || filepath.Base(args[0]) != "cullsnap" {
		return false
	}
	// As the shell found it: the name alone if it was looked up in PATH.
	path, err := exec.LookPath(args[0])
	if err != nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func terminal(cwd string) Terminal {
	at := Terminal{Dir: cwd}
	if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		at.TTY = true
		at.Width = columns(os.Stdout)
		// A shell or a script may say otherwise.
		if width, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && width > 0 {
			at.Width = width
		}
	}
	return at
}

// mcpArguments returns the connection asked for. asked is false unless the
// first argument is mcp. Every such start is the pipe's, also a mistyped one:
// a window of the app would leave the program waiting for an answer. id is ""
// for arguments it does not understand.
func mcpArguments(args []string) (id string, asked bool) {
	if len(args) < 2 || args[1] != "mcp" {
		return "", false
	}
	switch rest := args[2:]; {
	case len(rest) == 2 && rest[0] == "--connection":
		id = rest[1]
	case len(rest) == 1:
		id, _ = strings.CutPrefix(rest[0], "--connection=")
		if id == rest[0] {
			id = ""
		}
	}
	return id, true
}

// Run connects in and out with the app as the connection id, until either side
// ends. configDir is CullSnap's configuration folder. It returns the exit code
// and writes what is wrong to errOut, as in belongs to the protocol.
func Run(configDir, id string, in io.Reader, out, errOut io.Writer) int {
	err := run(configDir, id, in, out)
	if err == nil {
		return ExitDone
	}
	_, _ = fmt.Fprintln(errOut, "cullsnap:", err)
	var known failure
	if errors.As(err, &known) {
		return known.code
	}
	return ExitFailed
}

func run(configDir, id string, in io.Reader, out io.Writer) error {
	if !ValidID(id) {
		return failure{ExitUsage, "use: mcp --connection <id>, with the id that CullSnap shows"}
	}
	if os.Getenv(Switch) != "1" {
		return failure{ExitNotConnected, "connecting programs is not available in this version."}
	}
	dir := filepath.Join(configDir, Folder)
	secret, err := secretOf(dir, id)
	if err != nil {
		return err
	}
	conn, reader, err := greet(dir, Hello{V: Version, Connection: id, Secret: secret, Mode: ModeMCP})
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	sent, received := make(chan error, 1), make(chan error, 1)
	calls := newPending()
	go func() { // the program to the app: the end of standard input ends the pipe
		written := &lines{note: func(line []byte) { calls.note(line, true) }}
		_, err := io.Copy(conn, io.TeeReader(in, written))
		// A last call without a line end is a call all the same.
		if err == nil && len(written.rest) > 0 {
			calls.note(written.rest, true)
			_, err = conn.Write([]byte("\n"))
		}
		sent <- err
	}()
	go func() { // the app to the program
		_, err := io.Copy(io.MultiWriter(out, &lines{note: func(line []byte) { calls.note(line, false) }}), reader)
		received <- err
	}()
	select {
	case err = <-sent:
		if err == nil {
			return drain(calls, received)
		}
	case err = <-received:
		if err == nil {
			return errors.New("CullSnap ended the connection")
		}
	}
	if err != nil {
		return fmt.Errorf("the connection to CullSnap broke: %w", err)
	}
	return nil
}

func secretOf(dir, id string) (string, error) {
	secret, err := os.ReadFile(filepath.Join(dir, SecretFile(id)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", failure{ExitNotConnected, "CullSnap does not know this connection; add it again in Settings."}
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the connection's secret: %w", err)
	}
	return strings.TrimSpace(string(secret)), nil
}

// drain waits for the answers on their way once the input has ended. Closing
// only the sending half would not do, as the app's side drops what it has not
// answered when its input ends.
func drain(calls *pending, received <-chan error) error {
	limit := time.After(lastAnswers)
	for calls.count() > 0 {
		select {
		case <-calls.changed:
		case <-limit:
			return fmt.Errorf("%d calls got no answer in time: keep the input open until they do", calls.count())
		case err := <-received:
			if err == nil && calls.count() > 0 {
				err = errors.New("CullSnap ended the connection before every call was answered")
			}
			return err
		}
	}
	return nil
}

// greet reaches the app and proves which connection this is. What follows the
// answer is read from the reader it returns.
func greet(dir string, hello Hello) (net.Conn, io.Reader, error) {
	address, err := os.ReadFile(filepath.Join(dir, AddressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, notRunning()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to find CullSnap: %w", err)
	}
	socket := string(address)
	err = checkFolder(filepath.Dir(socket))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, notRunning()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("nothing was sent, as CullSnap's socket is not in a private folder: %w", err)
	}
	conn, err := net.DialTimeout("unix", socket, answerLimit)
	if err != nil {
		return nil, nil, notRunning()
	}
	reader, err := handshake(conn, hello)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	// What came with the answer first, then the connection itself.
	early := io.LimitReader(reader, int64(reader.Buffered()))
	return conn, io.MultiReader(early, reread.Conn(conn)), nil
}

func handshake(conn net.Conn, hello Hello) (*bufio.Reader, error) {
	// Before the secret leaves: whoever listens has to be this user.
	if err := samePeer(conn); err != nil {
		return nil, fmt.Errorf("the program that listens is not trusted: %w", err)
	}
	if err := conn.SetDeadline(time.Now().Add(answerLimit)); err != nil {
		return nil, fmt.Errorf("failed to limit the greeting: %w", err)
	}
	line, err := json.Marshal(hello) // #nosec G117 -- sending the secret to the app is the point
	if err != nil {
		return nil, fmt.Errorf("failed to encode the greeting: %w", err)
	}
	// At once: on Windows a program that has sent nothing can miss that its
	// connection was closed.
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("failed to greet CullSnap: %w", err)
	}
	reader := bufio.NewReader(conn)
	answer, err := reader.ReadString('\n')
	if err != nil {
		return nil, errors.New("CullSnap is busy or closing, try again")
	}
	if answer != Accepted {
		return nil, refusal(answer)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("failed to lift the greeting's limit: %w", err)
	}
	return reader, nil
}

// refusal is what a "no <code> <sentence>" line means for the exit code.
func refusal(answer string) error {
	code, sentence, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(answer), "no "), " ")
	switch code {
	case CodeUnknown, CodePaused, CodeConsent:
		return failure{ExitNotConnected, sentence}
	}
	return errors.New(sentence)
}
