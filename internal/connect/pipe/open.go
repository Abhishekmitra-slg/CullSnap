package pipe

import (
	"context"
	"cullsnap/internal/applock"
	"cullsnap/internal/hiddenexec"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// appFile names the app, for the `cullsnap` of Windows, which is a program of
// its own and can't tell where the app lies.
const appFile = "app"

// Tests replace these.
var (
	startApp = start
	openWait = 20 * time.Second
)

// Lasting is the file that starts the app again once this run of it has ended:
// executable, or the AppImage that it runs from. An AppImage's program lies in a
// folder that goes away with it. appImage and appDir are the variables of the
// AppImage, which every program started from one hands on, a terminal for one,
// so they count only if we run from there.
func Lasting(executable, appImage, appDir string) string {
	if appImage != "" && appDir != "" {
		if rel, err := filepath.Rel(appDir, executable); err == nil && filepath.IsLocal(rel) {
			return appImage
		}
	}
	return executable
}

// NoteApp writes down where the app is, for `cullsnap open` on Windows.
func NoteApp(configDir, executable string) error {
	path := filepath.Join(configDir, Folder, appFile)
	if err := os.WriteFile(path, []byte(executable), 0o600); err != nil {
		return fmt.Errorf("failed to note where CullSnap is: %w", err)
	}
	return nil
}

// running reports whether CullSnap takes connections now.
func running(configDir string) (bool, error) {
	address, err := os.ReadFile(filepath.Join(configDir, Folder, AddressFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to find CullSnap: %w", err)
	}
	conn, err := net.DialTimeout("unix", string(address), answerLimit)
	if err != nil {
		return false, nil
	}
	_ = conn.Close()
	return true, nil
}

// waitFor asks until is says yes, for openWait at most.
func waitFor(is func() (bool, error)) (bool, error) {
	for end := time.Now().Add(openWait); ; time.Sleep(100 * time.Millisecond) {
		yes, err := is()
		if err != nil || yes || time.Now().After(end) {
			return yes, err
		}
	}
}

// startIfNone starts the app unless one runs, whether or not it takes
// connections: there must never be a second.
func startIfNone(configDir string) (err error) {
	// Held until the app is there, so that a second `open` waits instead of
	// starting another.
	release, err := applock.Take(filepath.Join(configDir, applock.OpeningName), openWait)
	if err != nil {
		return fmt.Errorf("failed to wait for another start of CullSnap: %w", err)
	}
	defer func() { err = errors.Join(err, release()) }()
	is := func() (bool, error) { return applock.Held(filepath.Join(configDir, applock.Name)) }
	up, err := is()
	if err != nil || up {
		return err
	}
	app, err := appPath(configDir)
	if err != nil {
		return failure{ExitFailed, "CullSnap can't be started from here, start it yourself: " + err.Error()}
	}
	if err := startApp(appCommand(runtime.GOOS, app, os.Getenv)); err != nil {
		return fmt.Errorf("failed to start CullSnap: %w", err)
	}
	if up, err = waitFor(is); err != nil {
		return err
	}
	if !up {
		return failure{ExitNotRunning, "CullSnap was started but is not there"}
	}
	return nil
}

// open starts the app if none runs, and waits until it takes commands.
func open(configDir string, rest []string, out io.Writer) (int, error) {
	if len(rest) > 0 {
		return 0, failure{ExitUsage, "open takes nothing more: showing a folder from a command is not there yet"}
	}
	if err := startIfNone(configDir); err != nil {
		return 0, err
	}
	up, err := waitFor(func() (bool, error) { return running(configDir) })
	if err != nil {
		return 0, err
	}
	if !up {
		return 0, failure{ExitNotRunning, "CullSnap is running but takes no commands. It does while a connection is switched on."}
	}
	_, _ = fmt.Fprintln(out, "CullSnap is running.")
	return ExitDone, nil
}

// appCommand is what opens the app on goos.
func appCommand(goos, app string, env func(string) string) (name string, args []string) {
	bundle, _, inBundle := strings.Cut(app, ".app/Contents/MacOS/")
	if goos != "darwin" || !inBundle {
		return app, nil
	}
	// Through the system, so that macOS asks for access to folders in
	// CullSnap's name and not in the terminal's.
	for _, key := range []string{Switch, "CULLSNAP_DATA_DIR"} {
		if value := env(key); value != "" {
			args = append(args, "--env", key+"="+value)
		}
	}
	return "/usr/bin/open", append(args, bundle+".app")
}

// start runs the app on its own: it outlives the terminal and holds none of
// its pipes, or a script that reads our output would wait for the app to end.
func start(name string, args []string) error {
	cmd := hiddenexec.CommandContext(context.Background(), name, args...)
	cmd.Dir = filepath.Dir(name) // not the folder of the terminal, which may be on a card
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
