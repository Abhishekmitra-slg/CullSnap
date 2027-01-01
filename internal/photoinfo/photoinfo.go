// Package photoinfo reads when a photo was taken and how large it is, without decoding
// the picture.
package photoinfo

import (
	"bytes"
	"cullsnap/internal/exif"
	"cullsnap/internal/heic"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // headers are read with image.DecodeConfig
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Info is what one photo file says about itself. Missing values are zero.
type Info struct {
	// TakenAt is the camera's local time, such as "2026-05-01T14:03:09.25".
	TakenAt string
	// Width and Height are those of the picture the viewer shows, after turning it.
	Width, Height int
	// Orientation is the EXIF orientation of that picture, from 1 to 8, or 0 if unknown.
	Orientation int
}

// Read reads a photo. It fails only if nothing at all could be learned, so that a photo
// with a readable date and a damaged picture, or the reverse, keeps what it has.
func Read(path string) (info Info, err error) {
	// Files are untrusted and callers run in goroutines, where a panic ends the app.
	defer func() {
		if r := recover(); r != nil {
			info, err = Info{}, fmt.Errorf("reading %s panicked: %v", filepath.Base(path), r)
		}
	}()

	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case raw.IsRAWExt(ext):
		info, err = readRAW(path, ext)
	case raw.IsHEICExt(ext):
		info, err = readHEIC(path)
	default:
		info, err = readPicture(path)
	}
	// What a failed read left out would be stored as missing for good.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return Info{}, err
	}
	if info == (Info{}) {
		if err == nil {
			err = errors.New("the file holds no date and no size")
		}
		return info, err
	}
	if err != nil {
		logger.Log.Debug("photoinfo: read in part", "path", path, "error", err)
	}
	return info, nil
}

// TakenAt returns when the photo at path was taken, as "2026-05-01T14:03:09.25" in
// the camera's time, or "" if the file does not say. Unlike Read it leaves the size
// alone, which for a RAW file would mean reading its whole preview. That is only
// done where the file itself holds no date, as with RAF and RW2.
func TakenAt(path string) (date string, err error) {
	// Files are untrusted and callers run in goroutines, where a panic ends the app.
	defer func() {
		if r := recover(); r != nil {
			date, err = "", fmt.Errorf("reading %s panicked: %v", filepath.Base(path), r)
		}
	}()

	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case raw.IsRAWExt(ext):
		if date, err = rawFileDate(path, ext); err != nil || date != "" {
			return date, err
		}
		preview, err := rawPreview(path)
		if err != nil {
			return "", err
		}
		return fromExif(bytes.NewReader(preview), int64(len(preview))).TakenAt, nil
	case raw.IsHEICExt(ext):
		_, _, tiff, err := heic.Metadata(path)
		if err == nil {
			return fromExif(bytes.NewReader(tiff), int64(len(tiff))).TakenAt, nil
		}
		// A JPEG under this name is read below.
	}
	return fileDate(path)
}

// fileDate reads the date from the EXIF data of the file itself.
func fileDate(path string) (string, error) {
	f, size, err := open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only
	date := fromExif(f, size).TakenAt
	if f.err != nil {
		return "", fmt.Errorf("failed to read: %w", f.err)
	}
	return date, nil
}

// rawFileDate reads the date that a RAW file holds outside of its preview. It is ""
// for the makers that only put it into the preview.
func rawFileDate(path, ext string) (string, error) {
	switch ext {
	case ".cr3":
		data, err := raw.CR3Exif(path)
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			return "", fmt.Errorf("failed to read CR3: %w", err)
		}
		if err != nil {
			return "", nil // the preview may still have it
		}
		return fromExif(bytes.NewReader(data), int64(len(data))).TakenAt, nil
	case ".raf": // only its preview has the date
		return "", nil
	}
	return fileDate(path)
}

// rawPreview returns the preview of a RAW file. It is taken from the cache of the
// viewer if it is there. It is not put there, because that cache has no limit, and a
// folder of RAW files would fill gigabytes of it.
func rawPreview(path string) ([]byte, error) {
	preview, err := raw.GetCachedPreview(path)
	if err == nil {
		return preview, nil
	}
	if preview, err = raw.ReadFullPreview(path); err != nil {
		return nil, fmt.Errorf("failed to read the preview: %w", err)
	}
	return preview, nil
}

// fromExif reads the date and orientation of the EXIF data in r, if there is any.
func fromExif(r io.ReaderAt, size int64) Info {
	data, err := exif.Decode(r, size)
	if err != nil {
		return Info{}
	}
	return Info{TakenAt: data.LocalTime, Orientation: data.Orientation}
}

// setSize reads the header of a picture and turns its size as the orientation says.
func (i *Info) setSize(r io.Reader) error {
	config, _, err := image.DecodeConfig(r)
	if err != nil {
		return fmt.Errorf("failed to read the picture header: %w", err)
	}
	i.Width, i.Height = config.Width, config.Height
	if i.Orientation >= 5 { // turned by a quarter
		i.Width, i.Height = i.Height, i.Width
	}
	return nil
}

// file is what is read from an open photo.
type file interface {
	io.ReadCloser
	io.ReaderAt
	Stat() (fs.FileInfo, error)
}

// openFile is replaced in tests.
var openFile = func(path string) (file, error) { return os.Open(path) }

// watched remembers the first failed read, because the EXIF reader takes one for data
// that is not there.
type watched struct {
	file
	err error
}

func (w *watched) note(err error) {
	if w.err == nil && err != nil && !errors.Is(err, io.EOF) {
		w.err = err
	}
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.file.Read(p)
	w.note(err)
	return n, err
}

func (w *watched) ReadAt(p []byte, off int64) (int, error) {
	n, err := w.file.ReadAt(p, off)
	w.note(err)
	return n, err
}

// open opens a photo and returns its size.
func open(path string) (*watched, int64, error) {
	f, err := openFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open: %w", err)
	}
	stat, err := f.Stat()
	if err != nil {
		_ = f.Close() // read-only
		return nil, 0, fmt.Errorf("failed to inspect: %w", err)
	}
	return &watched{file: f}, stat.Size(), nil
}

// readPicture reads a JPEG or PNG.
func readPicture(path string) (Info, error) {
	f, size, err := open(path)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = f.Close() }() // read-only
	info := fromExif(f, size)
	err = info.setSize(f)
	if f.err != nil {
		return Info{}, fmt.Errorf("failed to read: %w", f.err)
	}
	return info, err
}

// readRAW takes the size from the preview that the viewer shows. The date is in the RAW
// file itself for most makers, and else in the preview.
func readRAW(path, ext string) (Info, error) {
	date, err := rawFileDate(path, ext)
	if err != nil {
		return Info{}, err
	}
	// Nothing is kept of a file without a preview: the extractors do not all say
	// whether the file is damaged or could not be read just now.
	preview, err := rawPreview(path)
	if err != nil {
		return Info{}, err
	}
	info := fromExif(bytes.NewReader(preview), int64(len(preview)))
	if date != "" {
		info.TakenAt = date
	}
	err = info.setSize(bytes.NewReader(preview))
	return info, err
}

// readHEIC reads a HEIC or HEIF photo, or a JPEG under such a name.
func readHEIC(path string) (Info, error) {
	width, height, tiff, err := heic.Metadata(path)
	if err != nil {
		if info, jpegErr := readPicture(path); jpegErr == nil {
			return info, nil
		}
		return Info{}, fmt.Errorf("failed to read HEIC: %w", err)
	}
	info := fromExif(bytes.NewReader(tiff), int64(len(tiff)))
	// The size is that of the upright picture, which the converted copy also shows.
	info.Width, info.Height, info.Orientation = width, height, 1
	return info, nil
}
