package scanner

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	for ext := range raw.Extensions {
		allowedExtensions[ext] = true
	}
}

var allowedExtensions = map[string]bool{
	// Photos
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".heic": true,
	".heif": true,
	// Videos
	".mp4":  true,
	".mov":  true,
	".webm": true,
	".mkv":  true,
	".avi":  true,
}

// Summary counts what a scan left out, so that callers can tell the user why a
// folder shows fewer items than it holds.
type Summary struct {
	// HiddenFiles counts photos and videos whose name starts with a dot, such as
	// the "._IMG_1.jpg" companions macOS writes to memory cards and network drives.
	HiddenFiles int
	// HiddenFolders counts folders whose name starts with a dot, such as
	// ".Trashes" on a memory card. Nothing inside them is looked at.
	HiddenFolders int
	// Unreadable counts folders and files that could not be read.
	Unreadable int
}

// walker holds the state of one scan.
type walker struct {
	ctx       context.Context
	root      string
	batchSize int
	batchFn   func(batch []model.Photo, done bool)
	batch     []model.Photo
	summary   Summary
}

// IsHidden reports whether a walk of root leaves out the entry at path, because
// its name starts with a dot. Every walk that lists or moves the photos of a
// folder must apply this, or it acts on files that the user cannot see. The root
// is never hidden: the user chose to open it.
func IsHidden(root, path string) bool {
	return path != root && strings.HasPrefix(filepath.Base(path), ".")
}

// visit is the filepath.WalkDirFunc of a scan. Only a root that cannot be read
// ends the scan: one locked folder must not hide everything next to it.
func (w *walker) visit(path string, d os.DirEntry, err error) error {
	if ctxErr := w.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		if path == w.root {
			return err
		}
		w.summary.Unreadable++
		logDebug("scanner: skipping unreadable path", "path", path, "error", err)
		// For a folder that was only partly listed, nil keeps the entries that were read.
		return nil
	}

	hidden := IsHidden(w.root, path)

	if d.IsDir() {
		if hidden {
			w.summary.HiddenFolders++
			logDebug("scanner: skipping hidden folder", "path", path)
			return filepath.SkipDir
		}
		// Photos that were moved aside are not listed again.
		if path != w.root && filemove.IsOwnFolder(d.Name()) {
			return filepath.SkipDir
		}
		return nil
	}

	ext := strings.ToLower(filepath.Ext(path))
	if !allowedExtensions[ext] {
		return nil
	}

	if hidden {
		w.summary.HiddenFiles++
		logDebug("scanner: skipping hidden file", "path", path)
		return nil
	}

	info, err := d.Info()
	if err != nil {
		w.summary.Unreadable++
		logDebug("scanner: skipping unreadable file", "path", path, "error", err)
		return nil
	}

	w.add(path, ext, info)
	return nil
}

// add appends one photo or video and emits the batch once it is full.
func (w *walker) add(path, ext string, info os.FileInfo) {
	p := model.Photo{
		Path:    path,
		Size:    info.Size(),
		TakenAt: info.ModTime(),
		IsVideo: IsVideoExt(ext),
	}

	if raw.IsRAWExt(ext) {
		p.IsRAW = true
		p.RAWFormat = raw.FormatName(ext)
	}

	w.batch = append(w.batch, p)

	if len(w.batch) >= w.batchSize {
		w.emit(false)
		w.batch = w.batch[:0]
	}
}

// emit hands batchFn its own copy of the current batch.
func (w *walker) emit(done bool) {
	out := make([]model.Photo, len(w.batch))
	copy(out, w.batch)
	w.batchFn(out, done)
}

// ScanDirectoryStream walks root and calls batchFn with batches of photos.
// batchFn is called every batchSize files with done=false, and once more at the end
// with done=true (which may carry a non-empty final partial batch, or an empty batch
// for empty directories). Each batch is a fresh copy — safe to store without cloning.
// Hidden and unreadable entries below root are skipped; an error means that root
// itself could not be read.
func ScanDirectoryStream(root string, batchSize int, batchFn func(batch []model.Photo, done bool)) error {
	_, err := ScanDirectoryStreamSummary(context.Background(), root, batchSize, batchFn)
	return err
}

// ScanDirectoryStreamSummary is ScanDirectoryStream that also reports what was
// skipped and stops, with the context's error, once ctx is cancelled.
func ScanDirectoryStreamSummary(ctx context.Context, root string, batchSize int, batchFn func(batch []model.Photo, done bool)) (Summary, error) {
	if batchSize <= 0 {
		batchSize = 50
	}

	w := &walker{ctx: ctx, root: root, batchSize: batchSize, batchFn: batchFn}
	err := filepath.WalkDir(root, w.visit)

	// Final batch (may be empty for empty dirs)
	w.emit(true)

	if w.summary != (Summary{}) && logger.Log != nil {
		logger.Log.Info("scanner: skipped entries", "root", root,
			"hiddenFiles", w.summary.HiddenFiles,
			"hiddenFolders", w.summary.HiddenFolders,
			"unreadable", w.summary.Unreadable)
	}

	if err != nil {
		return w.summary, fmt.Errorf("failed to scan %s: %w", root, err)
	}
	return w.summary, nil
}

// logDebug logs when the app has set up a logger, which tests do not.
func logDebug(msg string, args ...any) {
	if logger.Log != nil {
		logger.Log.Debug(msg, args...)
	}
}

// ScanDirectory walks root and returns Photo structs for supported files.
// This is intentionally fast — it only reads file metadata (no thumbnails, no ffprobe).
// Thumbnail generation and video duration enrichment happen in app.go after scan completes.
func ScanDirectory(root string) ([]model.Photo, error) {
	var photos []model.Photo
	err := ScanDirectoryStream(root, 10000, func(batch []model.Photo, done bool) {
		photos = append(photos, batch...)
	})
	return photos, err
}

// IsVideoExt reports whether a lowercase file extension is a supported video format.
func IsVideoExt(ext string) bool {
	switch ext {
	case ".mp4", ".mov", ".webm", ".mkv", ".avi":
		return true
	}
	return false
}

// IsSupportedExt reports whether files with this extension are listed as photos or videos.
func IsSupportedExt(ext string) bool {
	return allowedExtensions[strings.ToLower(ext)]
}
