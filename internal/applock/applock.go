// Package applock tells whether CullSnap runs: every running app holds a shared
// lock, which the system lets go of when the app ends however it ends. It is
// what `cullsnap open` asks, as a second CullSnap must not be started: moves and
// exports of photos are kept apart inside one process only.
package applock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Name and OpeningName are the files in CullSnap's configuration folder: the one
// every app holds, and the one `cullsnap open` holds while it starts the app, so
// that two of them start one.
const (
	Name        = "app.lock"
	OpeningName = "opening.lock"
)

var errBusy = errors.New("the lock is held")

// A look at the lock holds it for a moment, which an app that starts waits out.
const (
	tries = 100
	pause = 10 * time.Millisecond
)

// Hold marks an app as running until release is called or the process ends.
// Several apps can hold it at once.
func Hold(path string) (release func() error, err error) {
	return lock(path, false, tries)
}

// Take locks path for the caller alone, waiting up to the time given.
func Take(path string, wait time.Duration) (release func() error, err error) {
	return lock(path, true, 1+int(wait/pause))
}

// Held reports whether anybody holds the lock at path.
func Held(path string) (bool, error) {
	release, err := lock(path, true, 1)
	if errors.Is(err, errBusy) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, release()
}

func lock(path string, alone bool, attempts int) (func() error, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("failed to make the folder of the lock: %w", err)
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("failed to open the lock: %w", err)
	}
	for {
		err = try(file, alone)
		if attempts--; err == nil {
			return file.Close, nil
		}
		if !errors.Is(err, errBusy) || attempts <= 0 {
			return nil, errors.Join(fmt.Errorf("failed to lock %s: %w", path, err), file.Close())
		}
		time.Sleep(pause)
	}
}
