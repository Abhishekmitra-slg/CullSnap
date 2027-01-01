package pipe

import (
	"bufio"
	"cullsnap/internal/paths"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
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
)

// answerLimit is how long the app has to answer the greeting.
const answerLimit = 10 * time.Second

type failure struct {
	code int
	text string
}

func (f failure) Error() string { return f.text }

func notRunning() error {
	return failure{ExitNotRunning, "CullSnap is not running. Start it and try again."}
}

// Main runs the pipe if the arguments are `mcp --connection <id>`, and then
// reports the exit code of the program. Call it before anything else in main,
// so that this start never opens a window, the database or the log.
func Main(args []string) (code int, ran bool) {
	id, asked := mcpArguments(args)
	if !asked {
		return 0, false
	}
	layout, err := paths.Resolve()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "cullsnap:", err)
		return ExitFailed, true
	}
	return Run(layout.Config, id, os.Stdin, os.Stdout, os.Stderr), true
}

// mcpArguments returns the connection asked for. asked is false for any other
// start of the program, which is the app's own.
func mcpArguments(args []string) (id string, asked bool) {
	if len(args) < 3 || args[1] != "mcp" || args[2] != "--connection" {
		return "", false
	}
	if len(args) == 4 {
		id = args[3]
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
	if os.Getenv(Switch) != "1" {
		return failure{ExitNotConnected, "connecting programs is not available in this version."}
	}
	if !ValidID(id) {
		return failure{ExitUsage, "use: mcp --connection <id>, with the id that CullSnap shows"}
	}
	dir := filepath.Join(configDir, Folder)
	secret, err := os.ReadFile(filepath.Join(dir, SecretFile(id)))
	if errors.Is(err, fs.ErrNotExist) {
		return failure{ExitNotConnected, "CullSnap does not know this connection; add it again in Settings."}
	}
	if err != nil {
		return fmt.Errorf("failed to read the connection's secret: %w", err)
	}
	conn, reader, err := greet(dir, Hello{V: Version, Connection: id, Secret: strings.TrimSpace(string(secret)), Mode: ModeMCP})
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	sent, received := make(chan error, 1), make(chan error, 1)
	go func() { // the program to the app: the end of standard input ends the pipe
		_, err := io.Copy(conn, in)
		sent <- err
	}()
	go func() { // the app to the program
		_, err := io.Copy(out, reader)
		received <- err
	}()
	select {
	case err = <-sent:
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

// greet reaches the app and proves which connection this is. What follows the
// answer is read from the reader it returns.
func greet(dir string, hello Hello) (net.Conn, *bufio.Reader, error) {
	address, err := os.ReadFile(filepath.Join(dir, AddressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, notRunning()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to find CullSnap: %w", err)
	}
	socket := string(address)
	if err := checkFolder(filepath.Dir(socket)); err != nil {
		return nil, nil, notRunning()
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
	return conn, reader, nil
}

func handshake(conn net.Conn, hello Hello) (*bufio.Reader, error) {
	// Before the secret leaves: whoever listens has to be this user.
	if err := SamePeer(conn); err != nil {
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
