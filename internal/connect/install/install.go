// Package install puts the `cullsnap` command where the person's terminal
// finds it, and takes it away again. On macOS and Linux it is a link to the
// app; on Windows a console program of its own, which the app carries and writes
// out, because a terminal neither waits for a windowed program nor shows its
// output. Nothing that CullSnap did not put there is replaced or removed.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// State says what is at the place of the command.
type State string

// The states of the command.
const (
	Missing     State = "missing"
	Installed   State = "installed"
	NeedsRepair State = "needsRepair" // ours, but of another CullSnap
	Foreign     State = "foreign"     // not ours, and left alone
)

// Status describes the command.
type Status struct {
	State     State
	Path      string // of the command
	Removable bool   // false for one somebody else made
	OnPath    bool   // whether a terminal is likely to find it by its name
}

// Command installs and removes the `cullsnap` command.
type Command interface {
	Status() (Status, error)
	Install() error // also repairs
	Remove() error
	// Refresh brings an installed copy up to date with this version of the app.
	Refresh() error
}

// ErrForeign means that another program called cullsnap is where ours would go.
var ErrForeign = errors.New("there is already a program called cullsnap there, and it is not replaced")

// changing is held while the command is installed, removed or brought up to
// date: the last happens at a start of the app, while the person may click.
var changing sync.Mutex

// record is what CullSnap remembers of its own install, to know it again.
type record struct {
	// Both hold the old and the new one while a change is under way, so that
	// what a stopped or refused change leaves is still known as ours.
	Targets []string `json:"targets,omitempty"` // of the link
	Hashes  []string `json:"hashes,omitempty"`  // of the written program

	AddedPath string `json:"addedPath,omitempty"` // what was put at the end of Path
}

// with returns list with value in it once.
func with(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(slices.Clone(list), value)
}

type recordFile string

func (f recordFile) read() (record, error) {
	var r record
	data, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("failed to read what was installed: %w", err)
	}
	// A damaged record only means that less is known to be ours.
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, nil
	}
	return r, nil
}

// write replaces the record whole: one cut short by a crash would make our own
// program look like somebody else's.
func (f recordFile) write(r record) (err error) {
	data, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("failed to note what was installed: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(string(f)), 0o700); err != nil {
		return fmt.Errorf("failed to note what was installed: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(string(f)), "install-*.new")
	if err != nil {
		return fmt.Errorf("failed to note what was installed: %w", err)
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, err = file.Write(data)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("failed to note what was installed: %w", err)
	}
	if err := os.Rename(file.Name(), string(f)); err != nil {
		return fmt.Errorf("failed to note what was installed: %w", err)
	}
	return nil
}

func (f recordFile) remove() error {
	if err := os.Remove(string(f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to forget what was installed: %w", err)
	}
	return nil
}
