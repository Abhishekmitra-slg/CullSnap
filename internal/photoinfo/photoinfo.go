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

// readPicture reads a JPEG or PNG.
func readPicture(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, fmt.Errorf("failed to open: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	stat, err := f.Stat()
	if err != nil {
		return Info{}, fmt.Errorf("failed to inspect: %w", err)
	}
	info := fromExif(f, stat.Size())
	err = info.setSize(f)
	return info, err
}

// readRAW takes the size from the preview that the viewer shows. The date is in the RAW
// file itself for most makers, and else in the preview.
func readRAW(path, ext string) (Info, error) {
	var date string
	switch ext {
	case ".cr3":
		if data, err := raw.CR3Exif(path); err == nil {
			date = fromExif(bytes.NewReader(data), int64(len(data))).TakenAt
		}
	case ".raf": // its preview has the date
	default:
		f, err := os.Open(path)
		if err != nil {
			return Info{}, fmt.Errorf("failed to open: %w", err)
		}
		stat, err := f.Stat()
		if err == nil {
			date = fromExif(f, stat.Size()).TakenAt
		}
		_ = f.Close() // read-only
	}

	// The preview is taken from the cache of the viewer if it is there. It is not put
	// there, because that cache has no limit, and a folder of RAW files would fill
	// gigabytes of it.
	preview, err := raw.GetCachedPreview(path)
	if err != nil {
		if preview, err = raw.ExtractFullPreview(path); err != nil {
			return Info{TakenAt: date}, fmt.Errorf("failed to read the preview: %w", err)
		}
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
