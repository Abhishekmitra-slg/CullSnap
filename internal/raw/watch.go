package raw

import (
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrPartlyRead means that a part of a RAW file could not be read.
var ErrPartlyRead = errors.New("preview: a part of the file could not be read")

// source is replaced in tests, which make reads fail.
var source = func(f *os.File) io.ReaderAt { return f }

// readWatch remembers the first failed read of a RAW file. The readers carry on after
// one, with a smaller preview or without the orientation, which is right for showing a
// photo and wrong for storing what was learned about it. A nil readWatch watches nothing.
type readWatch struct{ err error }

// note records a failure, unless it only says that the file ends here.
func (w *readWatch) note(err error) {
	if w != nil && w.err == nil && err != nil && !errors.Is(err, io.EOF) {
		w.err = err
	}
}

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
	w.watch.note(err)
	return n, err
}

// ViewerPreview is ExtractFullPreview that also says whether the whole file could be
// read. A preview found after a failed read can be smaller than the file has or turned
// wrong, so it may be shown but not kept.
func ViewerPreview(path string) (data []byte, complete bool, err error) {
	watch := &readWatch{}
	data, err = extractPreview(path, true, watch)
	if watch.err != nil {
		if err == nil {
			logger.Log.Debug("preview: found after a failed read", "path", path, "error", watch.err)
			return data, false, nil
		}
		return nil, false, fmt.Errorf("preview: failed to read the file: %w", watch.err)
	}
	return data, err == nil, err
}

// ReadFullPreview is ExtractFullPreview for a caller that stores what it learns. It also
// fails if any part of the file could not be read, even where a preview was found.
func ReadFullPreview(path string) ([]byte, error) {
	data, complete, err := ViewerPreview(path)
	if err == nil && !complete {
		return nil, ErrPartlyRead
	}
	return data, err
}
