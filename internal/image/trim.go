package image

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
)

// What thumbnails, converted HEIC photos and RAW previews may take up on the disk.
// All of them are made again when they are needed, so the limits only have to keep
// a long-used installation from filling the disk.
const (
	thumbLimit   = 1 << 30
	heicLimit    = 2 << 30
	previewLimit = 3 << 30
)

// Thumbnails are named by an MD5 sum, those of HEIC photos and converted HEIC
// photos by a SHA-256 sum.
var (
	thumbName       = regexp.MustCompile(`^([0-9a-f]{32}|[0-9a-f]{64})\.jpg$`)
	heicName        = regexp.MustCompile(`^[0-9a-f]{64}\.jpg$`)
	previewName     = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)
	previewLeftover = regexp.MustCompile(`^[0-9a-f]{32}\.jpg\.tmp$`)
)

// TrimThumbnails removes the thumbnails and converted HEIC photos that were unused
// the longest once they take up more than their limit. Only call it for the folder
// that CullSnap chose itself: another folder could hold the user's own files with
// names like these. It does not look into other folders below thumbsDir, where
// earlier versions kept imported photos.
func TrimThumbnails(ctx context.Context, thumbsDir string) error {
	var errs []error
	if err := trimMatching(ctx, thumbsDir, thumbLimit, thumbName, nil); err != nil {
		errs = append(errs, fmt.Errorf("failed to limit the thumbnails: %w", err))
	}
	if err := trimMatching(ctx, filepath.Join(thumbsDir, "heic"), heicLimit, heicName, nil); err != nil {
		errs = append(errs, fmt.Errorf("failed to limit the converted HEIC photos: %w", err))
	}
	return errors.Join(errs...)
}

// TrimPreviews does the same for the folder of RAW previews.
func TrimPreviews(ctx context.Context, previewsDir string) error {
	if err := trimMatching(ctx, previewsDir, previewLimit, previewName, previewLeftover); err != nil {
		return fmt.Errorf("failed to limit the RAW previews: %w", err)
	}
	return nil
}
