package image

import (
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/disintegration/imaging"
)

const (
	// MaxFaceCrops is how many faces of one photo are cut out by size. The ones the
	// caller asks for come on top.
	MaxFaceCrops = 6
	// faceCropSide is the largest side of a crop, in pixels of the photo. A larger face
	// is cut at its middle and not shrunk, because the crops are there to judge focus.
	faceCropSide = 400

	faceCropDir   = "faces"
	faceCropLimit = 500 << 20
	// faceCropVersion is part of every name, so that a change to how crops are made
	// makes them anew.
	faceCropVersion = "1"
)

// FaceCrop is one face cut out of a photo.
type FaceCrop struct {
	// Box is the face that was asked for, as an index into the boxes.
	Box int
	// File is the picture of it.
	File string
}

// FaceCrops returns pictures of the faces of a photo at its real pixels, turned the way
// the photo is shown, making them below cacheDir if needed. boxes are in a copy of the
// photo that is boxWidth wide. The largest faces are cut out, and those in always
// whatever their size: a face the app says something about has to be there to look
// at. key identifies the content of the photo. open returns
// the full JPEG or PNG of the photo, and is only called if a crop is missing. All crops
// come from one decode within the memory set aside for decoding, and ctx ends the wait
// for it, so that a photo that was left is not decoded.
func FaceCrops(ctx context.Context, cacheDir, key string, boxes []image.Rectangle, boxWidth int, open func() (io.ReadSeekCloser, error), always ...int) ([]FaceCrop, error) {
	if boxWidth <= 0 {
		return nil, fmt.Errorf("faces in a picture %d wide", boxWidth)
	}
	crops := shownFaces(boxes, always)
	missing := false
	for i := range crops {
		box := boxes[crops[i].Box]
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%v\x00%d", faceCropVersion, key, box, boxWidth))
		crops[i].File = filepath.Join(cacheDir, faceCropDir, fmt.Sprintf("cullsnap-%x.jpg", sum[:16]))
		if !Touch(crops[i].File) {
			missing = true
		}
	}
	if !missing {
		return crops, nil
	}

	source, err := open()
	if err != nil {
		return nil, fmt.Errorf("failed to open the photo: %w", err)
	}
	defer func() { _ = source.Close() }() // read-only

	config, format, err := image.DecodeConfig(source)
	if err != nil {
		return nil, fmt.Errorf("failed to read the picture header: %w", err)
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("failed to read the picture: %w", err)
	}
	var profile []byte
	if format == "jpeg" && config.ColorModel != color.CMYKModel {
		// Without it a wide-gamut face would look duller than in the photo.
		profile = iccSegments(source)
		if _, err := source.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("failed to read the picture: %w", err)
		}
	}

	var storeErr error
	_, err = decodeSmaller(ctx, source, true, func(photo image.Image) image.Image {
		scale := float64(photo.Bounds().Dx()) / float64(boxWidth)
		kept := crops[:0]
		for _, crop := range crops {
			region := faceRegion(boxes[crop.Box], scale, photo.Bounds())
			if region.Empty() {
				logger.Log.Debug("image: face outside of the photo", "face", boxes[crop.Box])
				continue
			}
			if err := storeWithProfile(imaging.Crop(photo, region), config.ColorModel, profile, crop.File); err != nil {
				storeErr = errors.Join(storeErr, err)
				continue
			}
			kept = append(kept, crop)
		}
		crops = kept
		return nil // only the files are wanted
	})
	if err != nil {
		return nil, fmt.Errorf("failed to decode the photo: %w", err)
	}
	if storeErr != nil {
		return nil, storeErr
	}
	return crops, nil
}

// ClearFacePictures removes every picture of a face below cacheDir, the crops and the
// pictures of people. It is for when the person has what is known about faces removed.
// The ones still wanted are cut again.
func ClearFacePictures(cacheDir string) error {
	people, err := filepath.Glob(filepath.Join(cacheDir, "face-*.jpg"))
	if err != nil {
		return fmt.Errorf("failed to list the pictures of people: %w", err)
	}
	var failed error
	for _, file := range people {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(cacheDir, faceCropDir)); err != nil {
		failed = errors.Join(failed, err)
	}
	if failed != nil {
		return fmt.Errorf("failed to remove the pictures of faces: %w", failed)
	}
	return nil
}

// shownFaces returns the faces worth showing, the largest first. Equal ones keep
// their order, so that the row of faces does not change from one call to the next.
func shownFaces(boxes []image.Rectangle, always []int) []FaceCrop {
	var crops []FaceCrop
	for i, box := range boxes {
		if !box.Empty() {
			crops = append(crops, FaceCrop{Box: i})
		}
	}
	area := func(c FaceCrop) int { return boxes[c.Box].Dx() * boxes[c.Box].Dy() }
	slices.SortStableFunc(crops, func(x, y FaceCrop) int { return area(y) - area(x) })
	kept := crops[:0]
	for rank, crop := range crops {
		if rank < MaxFaceCrops || slices.Contains(always, crop.Box) {
			kept = append(kept, crop)
		}
	}
	return kept
}

// faceRegion is faceSquare with a largest side, around the same middle.
func faceRegion(box image.Rectangle, scale float64, bounds image.Rectangle) image.Rectangle {
	square := faceSquare(box, scale, bounds)
	if square.Dx() <= faceCropSide {
		return square
	}
	middleX := int(float64(box.Min.X+box.Max.X) / 2 * scale)
	middleY := int(float64(box.Min.Y+box.Max.Y) / 2 * scale)
	left := max(0, min(middleX-faceCropSide/2, bounds.Dx()-faceCropSide))
	top := max(0, min(middleY-faceCropSide/2, bounds.Dy()-faceCropSide))
	return image.Rect(left, top, left+faceCropSide, top+faceCropSide).Add(bounds.Min)
}
