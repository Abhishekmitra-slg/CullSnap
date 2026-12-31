package raw

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// source is replaced in tests, which make reads fail.
var source = func(f *os.File) io.ReaderAt { return f }

// readWatch remembers the first failed read of a RAW file. The readers carry on after
// one, with a smaller preview or without the orientation, which is right for showing a
// photo and wrong for storing what was learned about it. A nil readWatch watches nothing.
type readWatch struct{ err error }

func (w *readWatch) reader(f *os.File) io.ReaderAt {
	if w == nil {
		return source(f)
	}
	return watchedReader{source(f), w}
}

type watchedReader struct {
	r     io.ReaderAt
	watch *readWatch
}

func (w watchedReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := w.r.ReadAt(p, off)
	if w.watch.err == nil && err != nil && !errors.Is(err, io.EOF) {
		w.watch.err = err
	}
	return n, err
}

// ReadFullPreview is ExtractFullPreview for a caller that stores what it learns. It also
// fails if any part of the file could not be read, even where another preview was found.
func ReadFullPreview(path string) ([]byte, error) {
	watch := &readWatch{}
	data, err := extractPreview(path, true, watch)
	if watch.err != nil {
		return nil, fmt.Errorf("preview: failed to read the file: %w", watch.err)
	}
	return data, err
}
