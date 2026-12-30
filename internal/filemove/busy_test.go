package filemove

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// holdingJournal opens the target after it was reserved, as a virus scanner would.
type holdingJournal struct {
	fakeJournal
	t *testing.T
}

func (j *holdingJournal) RecordMove(originalPath, movedPath string, size int64) (int64, error) {
	f, err := os.Open(movedPath)
	if err != nil {
		j.t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		time.Sleep(50 * time.Millisecond)
		_ = f.Close()
	}()
	j.t.Cleanup(func() { <-closed })
	return j.fakeJournal.RecordMove(originalPath, movedPath, size)
}

// Only Windows blocks the move while the file is open.
func TestMoveDuplicate_WaitsForProgramThatHasTheTargetOpen(t *testing.T) {
	src := filepath.Join(t.TempDir(), "photo.jpg")
	writeFile(t, src, "photo")
	journal := &holdingJournal{fakeJournal: fakeJournal{records: map[int64]string{}}, t: t}
	moves, err := Together([]string{src}, testFolder, journal)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, moves[0].MovedPath, "photo")
}

func TestMoveDuplicate_BusyFile(t *testing.T) {
	errBusy := errors.New("access denied")
	isBusy = func(err error) bool { return errors.Is(err, errBusy) }
	t.Cleanup(func() { isBusy, renameFile = isBusyError, os.Rename })

	t.Run("becomes free", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "photo.jpg")
		writeFile(t, src, "photo")
		calls := 0
		renameFile = func(from, to string) error {
			if calls++; calls < 3 {
				return errBusy
			}
			return os.Rename(from, to)
		}
		moved, err := moveOne(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertContent(t, moved, "photo")
		if calls != 3 {
			t.Errorf("expected 3 attempts, got %d", calls)
		}
	})
	t.Run("other program replaces it while waiting", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "photo.jpg")
		dst := filepath.Join(dir, "duplicates", "photo.jpg")
		writeFile(t, src, "photo")
		calls := 0
		renameFile = func(_, to string) error {
			calls++
			writeFile(t, to, "other program")
			return errBusy
		}
		if _, err := moveOne(src, nil); err == nil {
			t.Fatal("expected an error")
		}
		assertContent(t, src, "photo")
		assertContent(t, dst, "other program")
		if calls != 1 {
			t.Errorf("expected no second attempt, got %d calls", calls)
		}
	})
	t.Run("move worked despite the error", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "photo.jpg")
		writeFile(t, src, "photo")
		renameFile = func(from, to string) error { return errors.Join(os.Rename(from, to), errBusy) }
		moved, err := moveOne(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertContent(t, moved, "photo")
	})
	t.Run("stays busy", func(t *testing.T) {
		calls := 0
		err := retryWhileBusy(func() error { calls++; return errBusy })
		if !errors.Is(err, errBusy) || calls != busyRetries+1 {
			t.Errorf("err=%v calls=%d", err, calls)
		}
	})
}

// While a delete waits for a busy file, another program can write a new one there.
func TestMoveDuplicate_ChecksAgainBeforeEveryDelete(t *testing.T) {
	errBusy := errors.New("access denied")
	setup := func(t *testing.T) (src, dst string) {
		t.Helper()
		isBusy = func(err error) bool { return errors.Is(err, errBusy) }
		renameFile = func(_, _ string) error { return errors.New("cross-device link") }
		t.Cleanup(func() {
			isBusy, renameFile, removeSource, removeCreated = isBusyError, os.Rename, os.Remove, os.Remove
		})
		dir := t.TempDir()
		src = filepath.Join(dir, "photo.jpg")
		writeFile(t, src, "photo")
		return src, filepath.Join(dir, "duplicates", "photo.jpg")
	}
	t.Run("source", func(t *testing.T) {
		src, dst := setup(t)
		calls := 0
		removeSource = func(path string) error {
			if calls++; calls > 1 {
				return os.Remove(path)
			}
			writeFile(t, path, "newer version")
			return errBusy
		}
		if _, err := moveOne(src, nil); err == nil {
			t.Fatal("expected an error")
		}
		assertContent(t, src, "newer version")
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			t.Errorf("expected the outdated copy to be gone, got %v", err)
		}
	})
	t.Run("unused copy", func(t *testing.T) {
		src, dst := setup(t)
		removeSource = func(string) error { return errors.New("permission denied") }
		calls := 0
		removeCreated = func(path string) error {
			if calls++; calls > 1 {
				return os.Remove(path)
			}
			writeFile(t, path, "other program")
			return errBusy
		}
		if _, err := moveOne(src, nil); err == nil {
			t.Fatal("expected an error")
		}
		assertContent(t, src, "photo")
		assertContent(t, dst, "other program")
	})
}
