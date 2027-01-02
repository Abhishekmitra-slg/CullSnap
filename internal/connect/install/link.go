package install

import (
	"cullsnap/internal/connect/pipe"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// link is the command of macOS and Linux.
type link struct {
	path   string   // where the link goes
	target string   // the app
	others []string // where somebody may have made the link themselves
	search string   // the PATH of the app
	record recordFile
	goos   string
}

// newLink makes the command for the app that runs as executable. appImage and
// appDir are the AppImage's variables.
func newLink(dir, executable, appImage, appDir, search, recordPath string, others []string) *link {
	target := pipe.Lasting(executable, appImage, appDir)
	return &link{
		path:   filepath.Join(dir, "cullsnap"),
		target: target,
		others: others,
		search: search,
		record: recordFile(recordPath),
		goos:   runtime.GOOS,
	}
}

// Status implements Command.
func (l *link) Status() (Status, error) {
	status := Status{State: Missing, Path: l.path, OnPath: l.onPath(l.path)}
	dest, err := os.Readlink(l.path)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		for _, other := range l.others {
			if dest, err := os.Readlink(other); err == nil && dest == l.target {
				return Status{State: Installed, Path: other, OnPath: true}, nil
			}
		}
		return status, nil
	default:
		if _, statErr := os.Lstat(l.path); statErr != nil {
			return status, fmt.Errorf("failed to look at %s: %w", l.path, err)
		}
		status.State = Foreign // a file or folder, not a link
		return status, nil
	}
	known, err := l.record.read()
	if err != nil {
		return status, err
	}
	switch {
	case dest == l.target:
		status.State, status.Removable = Installed, true
	// An app that was moved or renamed by an update keeps CullSnap in its name.
	case slices.Contains(known.Targets, dest) || strings.HasPrefix(filepath.Base(dest), "CullSnap"):
		status.State, status.Removable = NeedsRepair, true
	default:
		status.State = Foreign
	}
	return status, nil
}

func (l *link) onPath(path string) bool {
	return slices.Contains(filepath.SplitList(l.search), filepath.Dir(path))
}

// ErrTemporary is written for the person.
var ErrTemporary = errors.New("move CullSnap to your Applications folder first")

// Temporary reports whether the app runs from a place that will go away, so
// that nothing may point there: macOS runs a downloaded app from a made up
// folder until it has been moved, and a disk image gets ejected.
func Temporary(goos, path string) bool {
	return goos == "darwin" && (strings.Contains(path, "/AppTranslocation/") || strings.HasPrefix(path, "/Volumes/"))
}

// Install implements Command.
func (l *link) Install() error {
	changing.Lock()
	defer changing.Unlock()
	if Temporary(l.goos, l.target) {
		return ErrTemporary
	}
	status, err := l.Status()
	if err != nil {
		return err
	}
	switch status.State {
	case Installed:
		return nil
	case Foreign:
		return fmt.Errorf("failed to install at %s: %w", l.path, ErrForeign)
	}
	// Noted before anything is removed, with the old link's target kept.
	known, err := l.record.read()
	if err != nil {
		return err
	}
	known.Targets = with(known.Targets, l.target)
	if err := l.record.write(known); err != nil {
		return err
	}
	if status.State == NeedsRepair {
		if err := os.Remove(l.path); err != nil {
			return fmt.Errorf("failed to remove the old link: %w", err)
		}
	} else if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil { // #nosec G301 -- a folder of programs
		return fmt.Errorf("failed to make the folder of the command: %w", err)
	}
	// Symlink never replaces what has appeared meanwhile.
	if err := os.Symlink(l.target, l.path); err != nil {
		return fmt.Errorf("failed to make the link %s: %w", l.path, err)
	}
	known.Targets = []string{l.target}
	return l.record.write(known)
}

// Remove implements Command.
func (l *link) Remove() error {
	changing.Lock()
	defer changing.Unlock()
	status, err := l.Status()
	if err != nil {
		return err
	}
	if status.State == Foreign {
		return fmt.Errorf("failed to remove %s: %w", l.path, ErrForeign)
	}
	if status.Removable {
		if err := os.Remove(status.Path); err != nil {
			return fmt.Errorf("failed to remove the command: %w", err)
		}
	}
	return l.record.remove()
}

// Refresh implements Command. A link follows the app by itself, and one that
// leads elsewhere is repaired only when the person asks.
func (l *link) Refresh() error { return nil }
