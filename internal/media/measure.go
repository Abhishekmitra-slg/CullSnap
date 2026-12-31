package media

import (
	"context"
	"cullsnap/internal/image"
	"cullsnap/internal/raw"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LargePicture opens the picture of a photo in the large size, or what the large size
// would be made from if that is small enough or cannot be made smaller: the file
// itself, the preview of a RAW file or the JPEG of a HEIC file. It serves the same
// folders as the web address does, since a page asks for it.
func (h *Server) LargePicture(ctx context.Context, path string) (io.ReadSeekCloser, error) {
	filePath := filepath.Clean(path)
	if !h.isPathAllowed(filePath) {
		return nil, fmt.Errorf("%s is not in a folder that is open", filePath)
	}
	etag := fileETag(filePath)
	open := h.copySource(filePath, etag)
	if open == nil || etag == "" {
		return openFile(filePath)
	}
	// The key of serveSized, so that both share one copy.
	size := image.SizeLarge
	copyPath, err := h.sizes.Get(ctx, size, strings.Join([]string{string(size), filePath, etag, raw.PreviewVersion}, "\x00"), open)
	switch {
	case err == nil:
		return openFile(copyPath)
	case errors.Is(err, image.ErrUseOriginal):
		return open()
	}
	return nil, fmt.Errorf("failed to make a smaller copy of %s: %w", filePath, err)
}

func openFile(path string) (io.ReadSeekCloser, error) {
	f, err := os.Open(path) //nolint:gosec // an allowed photo or a copy made here
	if err != nil {
		return nil, fmt.Errorf("failed to open the picture: %w", err)
	}
	return f, nil
}

// FullPicture opens the photo at its real size, as a JPEG or PNG: the file itself, the
// preview of a RAW file or the JPEG of a HEIC file. It serves the same folders as the
// web address does, since a page asks for it.
func (h *Server) FullPicture(path string) (io.ReadSeekCloser, error) {
	filePath := filepath.Clean(path)
	if !h.isPathAllowed(filePath) {
		return nil, fmt.Errorf("%s is not in a folder that is open", filePath)
	}
	etag := fileETag(filePath)
	if open := h.copySource(filePath, etag); open != nil && etag != "" {
		return open()
	}
	return openFile(filePath)
}
