package logger

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
)

const (
	// maxLogBytes is the size at which the log starts over in a new file.
	maxLogBytes = 10 << 20
	// keptLogs is how many earlier files stay, so that a problem of the days
	// before can still be looked up.
	keptLogs = 3
)

// rotatingFile appends to a log file and starts a new one once it is full, so that
// the log cannot grow without limit over years of use. The full file is renamed to
// path.1, the one before to path.2, and so on.
type rotatingFile struct {
	path  string
	limit int64
	keep  int

	mu   sync.Mutex
	file *os.File // nil once closed, or if it could not be opened again
	size int64
}

func openRotating(path string, limit int64, keep int) (*rotatingFile, error) {
	r := &rotatingFile{path: path, limit: limit, keep: keep}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open() error {
	file, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return fmt.Errorf("failed to open the log: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("failed to read the size of the log: %w", err)
	}
	r.file, r.size = file, info.Size()
	return nil
}

// Write appends one record. A record is never split over two files.
func (r *rotatingFile) Write(record []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file != nil && r.size > 0 && r.size+int64(len(record)) > r.limit {
		r.rotate()
	}
	if r.file == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.file.Write(record)
	r.size += int64(n)
	if err != nil {
		return n, fmt.Errorf("failed to write to the log: %w", err)
	}
	return n, nil
}

// rotate moves the full file aside. If that fails, for example because Windows
// does not rename a file that another program has open, logging goes on in the
// same file and the next try is after another full file of records. There is no
// place to report it but the log itself.
func (r *rotatingFile) rotate() {
	closeErr := r.file.Close() // Windows cannot rename an open file
	r.file = nil

	var renameErr error
	for i := r.keep - 1; i >= 0; i-- {
		from := r.path
		if i > 0 {
			from = fmt.Sprintf("%s.%d", r.path, i)
		}
		err := os.Rename(from, fmt.Sprintf("%s.%d", r.path, i+1))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			renameErr = errors.Join(renameErr, err)
		}
	}

	if err := r.open(); err != nil {
		return // Write tries again and returns the error
	}
	if problem := errors.Join(closeErr, renameErr); problem != nil {
		r.size = 0
		_, _ = fmt.Fprintf(r.file, "{\"level\":\"WARN\",\"msg\":\"Failed to start a new log file\",\"error\":%q}\n", problem.Error())
	}
}

// Close closes the current file.
func (r *rotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	return err
}
