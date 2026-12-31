package media

import (
	"context"
	"cullsnap/internal/image"
	"cullsnap/internal/raw"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// LargePicture returns a file with the picture of a photo in the large size, or the
// photo itself if that is small enough or has no smaller copy. It serves the same
// folders as the web address does, since a page asks for it.
func (h *Server) LargePicture(ctx context.Context, path string) (string, error) {
	filePath := filepath.Clean(path)
	if !h.isPathAllowed(filePath) {
		return "", fmt.Errorf("%s is not in a folder that is open", filePath)
	}
	etag := fileETag(filePath)
	open := h.copySource(filePath, etag)
	if open == nil || etag == "" {
		return filePath, nil
	}
	// The key of serveSized, so that both share one copy.
	size := image.SizeLarge
	copyPath, err := h.sizes.Get(ctx, size, strings.Join([]string{string(size), filePath, etag, raw.PreviewVersion}, "\x00"), open)
	ext := strings.ToLower(filepath.Ext(filePath))
	switch {
	case err == nil:
		return copyPath, nil
	case errors.Is(err, image.ErrUseOriginal) && !raw.IsRAWExt(ext) && !raw.IsHEICExt(ext):
		return filePath, nil
	}
	return "", fmt.Errorf("failed to make a smaller copy of %s: %w", filePath, err)
}
