package pipe

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const usage = `cullsnap <words> [arguments] --connection <id>

  cullsnap help --connection <id>   lists the commands
  cullsnap status                   says whether CullSnap can be reached
  cullsnap version
  cullsnap mcp --connection <id>    for programs that speak MCP

CullSnap shows the id of a connection where the connection is set up.
`

// Terminal is where a command was typed.
type Terminal struct {
	Dir   string // relative paths start here
	TTY   bool
	Width int // 0 if unknown
}

// Command runs one line of `cullsnap`, args being what follows the program's
// name, and returns its exit code. The app reads the line and writes the answer,
// so that this program never has to change for a new command; it only carries
// the input, and writes pictures with the rights of whoever typed the line.
func Command(configDir, version string, args []string, at Terminal, in io.Reader, out, errOut io.Writer) int {
	code, err := command(configDir, version, args, at, in, out, errOut)
	if err == nil {
		return code
	}
	_, _ = fmt.Fprintln(errOut, "cullsnap:", err)
	var known failure
	if errors.As(err, &known) {
		return known.code
	}
	return ExitFailed
}

// line is what this program has to know of a command line. The rest is the app's.
type line struct {
	id, to      string
	input, json bool // it reads its standard input; it writes JSON
	rest        []string
}

func read(args []string) line {
	var l line
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			l.rest = append(l.rest, args[i:]...)
			break
		}
		name, value, joined := strings.Cut(arg, "=")
		if !joined && i+1 < len(args) {
			value = args[i+1]
		}
		switch name {
		case "--connection":
			l.id = value
			if !joined {
				i++
			}
			continue
		case "--to":
			l.to = value
		case "--json":
			l.json = true
		}
		l.input = l.input || arg == "-" || arg == "--input=-"
		l.rest = append(l.rest, arg)
	}
	return l
}

func command(configDir, version string, args []string, at Terminal, in io.Reader, out, errOut io.Writer) (int, error) {
	l := read(args)
	first := ""
	if len(l.rest) > 0 {
		first = l.rest[0]
	}
	switch {
	case l.id == "" && slices.Contains([]string{"", "help", "--help", "-h"}, first):
		_, _ = io.WriteString(out, usage)
		return ExitDone, nil
	case first == "version" || first == "--version":
		_, _ = fmt.Fprintln(out, "cullsnap", version)
		return ExitDone, nil
	case first == "status":
		return status(configDir, out)
	case first == "open":
		return 0, failure{ExitUsage, "open is not available in this version."}
	case l.id == "":
		return 0, failure{ExitUsage, "add --connection <id>, with the id that CullSnap shows"}
	case !ValidID(l.id):
		return 0, failure{ExitUsage, "that is no connection's id"}
	case os.Getenv(Switch) != "1":
		return 0, failure{ExitNotConnected, "connecting programs is not available in this version."}
	}
	// Before the app is asked to make pictures that could not be saved.
	if l.to != "" {
		if info, err := os.Stat(inside(at.Dir, l.to)); err != nil || !info.IsDir() {
			return 0, failure{ExitUsage, "--to has to name a folder that is there"}
		}
	}
	dir := filepath.Join(configDir, Folder)
	secret, err := secretOf(dir, l.id)
	if err != nil {
		return 0, err
	}
	hello := Hello{
		V: Version, Connection: l.id, Secret: secret, Mode: ModeCLI,
		Args: l.rest, Dir: at.Dir, TTY: at.TTY, Width: at.Width,
	}
	// The app would take a longer greeting for a wrong one.
	if encoded, err := json.Marshal(hello); err != nil || len(encoded) >= MaxHello { // #nosec G117 -- measured, not kept
		return 0, failure{ExitUsage, "too many arguments: give them one a line on standard input, with -"}
	}
	// Before connecting: what writes the input may be slow, and connections are few.
	input, err := readInput(l.input, in)
	if err != nil {
		return 0, err
	}
	conn, reader, err := greet(dir, hello)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	if err := send(conn, input); err != nil {
		return 0, err
	}
	paths := out
	if l.json {
		paths = errOut // standard output holds JSON only
	}
	return receive(reader, l.to, at.Dir, out, errOut, paths)
}

func inside(cwd, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

func status(configDir string, out io.Writer) (int, error) {
	address, err := os.ReadFile(filepath.Join(configDir, Folder, AddressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, notRunning()
	}
	if err != nil {
		return 0, fmt.Errorf("failed to find CullSnap: %w", err)
	}
	conn, err := net.DialTimeout("unix", string(address), answerLimit)
	if err != nil {
		return 0, notRunning()
	}
	_ = conn.Close()
	_, _ = fmt.Fprintln(out, "CullSnap is running.")
	return ExitDone, nil
}

// readInput returns the command's input, which is nil unless the line asks for
// it: a script's loop must not lose its own input to a command.
func readInput(wanted bool, in io.Reader) ([]byte, error) {
	if !wanted {
		return nil, nil
	}
	input, err := io.ReadAll(io.LimitReader(in, MaxInput+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the input: %w", err)
	}
	if len(input) > MaxInput {
		return nil, failure{ExitUsage, "the input is too large"}
	}
	return input, nil
}

func send(to io.Writer, input []byte) error {
	if len(input) > 0 {
		if err := WriteFrame(to, FrameInput, input); err != nil {
			return err
		}
	}
	return WriteFrame(to, FrameEnd, nil)
}

func receive(from io.Reader, to, cwd string, out, errOut, paths io.Writer) (int, error) {
	for {
		kind, data, err := ReadFrame(from, MaxFrame)
		if err != nil {
			return 0, errors.New("CullSnap ended the connection before it had answered")
		}
		switch kind {
		case FrameOutput:
			_, err = out.Write(data)
		case FrameError:
			_, err = errOut.Write(data)
		case FrameFile:
			var path string
			if path, err = save(to, cwd, data); err == nil {
				_, err = fmt.Fprintln(paths, path)
			}
		case FrameExit:
			if len(data) != 1 {
				return 0, errors.New("CullSnap sent an exit code that cannot be read")
			}
			return int(data[0]), nil
		default:
			return 0, errors.New("CullSnap sent what this version cannot read")
		}
		if err != nil {
			return 0, err
		}
	}
}

// save writes a picture into the folder named with --to, and never over a file.
func save(to, cwd string, data []byte) (string, error) {
	if to == "" || len(data) < 2 || len(data) < 2+int(binary.BigEndian.Uint16(data)) {
		return "", errors.New("CullSnap sent a file that was not asked for or cannot be read")
	}
	end := 2 + int(binary.BigEndian.Uint16(data))
	name := string(data[2:end])
	if name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) || name == "." || name == ".." {
		return "", errors.New("CullSnap sent a file name with a path in it")
	}
	path := filepath.Join(inside(cwd, to), name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G703 -- a folder the caller names, a name without a path
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%s is there already and is not replaced", path)
	}
	if err != nil {
		return "", fmt.Errorf("failed to write a picture: %w", err)
	}
	_, err = io.Copy(file, bytes.NewReader(data[end:]))
	if err := errors.Join(err, file.Close()); err != nil {
		// Half a picture of this call's own, which would block the next try.
		return "", errors.Join(fmt.Errorf("failed to write a picture: %w", err), os.Remove(path))
	}
	return path, nil
}
