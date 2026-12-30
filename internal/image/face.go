package image

import (
	"context"
	"crypto/md5"
	"cullsnap/internal/logger"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/disintegration/imaging"
)

const (
	// facePictureSide is enough for the small circle in the AI panel on a sharp screen.
	facePictureSide = 160
	// facePictureMargin shows some hair and neck. The detector's box ends at the skin.
	facePictureMargin = 1.5
)

// FacePicture returns the path of a small square picture of one face in a photo,
// creating it if needed. box is the face in a copy of the photo that is boxWidth
// wide. The picture is cut from the photo itself, because a face in a group photo is
// only a few pixels wide in the thumbnail.
func (tc *ThumbCache) FacePicture(ctx context.Context, path string, modTime time.Time, box image.Rectangle, boxWidth int) (string, error) {
	if box.Empty() || boxWidth <= 0 {
		return "", fmt.Errorf("no face at %v in a picture %d wide", box, boxWidth)
	}
	key := md5.Sum(fmt.Appendf(nil, "%s_%d_%v_%d", path, modTime.UnixNano(), box, boxWidth)) //nolint:gosec // a file name, not a secret
	target := filepath.Join(tc.cacheDir, fmt.Sprintf("face-%x.jpg", key))
	if _, err := os.Stat(target); err == nil {
		return target, nil
	}

	// One at a time: the panel asks for everyone at once, and full-size photos take
	// a lot of memory.
	tc.faceMu.Lock()
	defer tc.faceMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err // The app closes, and must not wait for everyone in the queue.
	}
	if _, err := os.Stat(target); err == nil {
		return target, nil
	}

	img, err := tc.LoadForAnalysis(path)
	if err != nil {
		return "", err
	}
	square := faceSquare(box, float64(img.Bounds().Dx())/float64(boxWidth), img.Bounds())
	if square.Empty() {
		return "", fmt.Errorf("the face at %v is outside of %s", box, filepath.Base(path))
	}
	face := imaging.Fill(imaging.Crop(img, square), facePictureSide, facePictureSide, imaging.Center, imaging.Lanczos)
	if err := storeThumbnail(face, target); err != nil {
		return "", err
	}
	logger.Log.Debug("image: created face picture", "path", path, "face", box)
	return target, nil
}

// faceSquare returns the part of a photo to show for a face, which is a square with
// a margin. At the edge of the photo it moves inwards, so that the face stays round.
func faceSquare(box image.Rectangle, scale float64, bounds image.Rectangle) image.Rectangle {
	side := int(float64(max(box.Dx(), box.Dy())) * scale * facePictureMargin)
	side = min(side, bounds.Dx(), bounds.Dy())
	centerX := int(float64(box.Min.X+box.Max.X) / 2 * scale)
	centerY := int(float64(box.Min.Y+box.Max.Y) / 2 * scale)
	left := max(0, min(centerX-side/2, bounds.Dx()-side))
	top := max(0, min(centerY-side/2, bounds.Dy()-side))
	return image.Rect(left, top, left+side, top+side).Add(bounds.Min)
}
