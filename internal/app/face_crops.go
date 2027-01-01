package app

import (
	"context"
	"cullsnap/internal/heic"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strconv"
	"strings"
)

// PhotoFace is one face of a photo, cut out at the photo's real pixels.
type PhotoFace struct {
	// Picture is the path of the crop.
	Picture string `json:"picture"`
	// ClusterID is the person, and 0 for a face that belongs to no group.
	ClusterID int `json:"clusterId"`
	// X and Y are the middle of the face as parts of the photo's width, so that a view
	// of the photo can go there.
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Eyes is "closed" (they may be), "unsure" or "".
	Eyes string `json:"eyes"`
}

// GetFaceCrops returns the faces of one photo at its real pixels, the largest first,
// to judge whether the eyes are sharp. A newer call ends the one before, so that only
// the photo that is looked at is decoded.
func (a *App) GetFaceCrops(path string) (faces []PhotoFace, err error) {
	ctx, end, err := a.begin("faces of a photo")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	// Also before the cache is looked at: faces of a closed folder are not handed out.
	if a.PathAllowed == nil || !a.PathAllowed(path) {
		return nil, fmt.Errorf("%s is not in a folder that is open", path)
	}
	faces = []PhotoFace{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.replaceFaceRead(cancel)

	stored, err := a.currentFaces(path)
	if err != nil || len(stored.boxes) == 0 {
		return faces, err
	}
	if a.thumbCache == nil || a.FullPicture == nil {
		return nil, errors.New("photos cannot be read")
	}
	key := strings.Join([]string{path, fmt.Sprint(stored.file.Size(), stored.file.ModTime().UnixNano()), raw.PreviewVersion, strconv.Itoa(heic.ConversionVersion)}, "\x00")
	var closed []int // Info counts them, so each has to be in the list
	for i, eyes := range stored.eyes {
		if eyes == eyesMayBeClosed {
			closed = append(closed, i)
		}
	}
	crops, err := cullImage.FaceCrops(ctx, a.thumbCache.CacheDir(), key, stored.boxes, scoringWidth, func() (io.ReadSeekCloser, error) {
		return a.FullPicture(path)
	}, closed...)
	if errors.Is(err, context.Canceled) {
		logger.Log.Debug("app: faces of a photo that was left", "path", path)
		return faces, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to cut out the faces: %w", err)
	}
	for _, crop := range crops {
		box := stored.boxes[crop.Box]
		faces = append(faces, PhotoFace{
			Picture:   crop.File,
			ClusterID: stored.people[crop.Box],
			Eyes:      stored.eyes[crop.Box],
			// Both are measured in the copy that is scoringWidth wide.
			X: float64(box.Min.X+box.Max.X) / 2 / scoringWidth,
			Y: float64(box.Min.Y+box.Max.Y) / 2 / scoringWidth,
		})
	}
	return faces, nil
}

type storedFaces struct {
	file   os.FileInfo
	boxes  []image.Rectangle
	people []int
	eyes   []string
}

// currentFaces returns the faces that were found in the file as it is now.
func (a *App) currentFaces(path string) (found storedFaces, err error) {
	detections, err := a.store.GetFaceDetections(path)
	if err != nil || len(detections) == 0 {
		return found, err
	}
	score, err := a.store.GetAIScore(path)
	if err != nil {
		return found, fmt.Errorf("failed to load the score: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return found, fmt.Errorf("failed to read the photo: %w", err)
	}
	// Someone else could be at those places in a changed file, and in a photo that was
	// analyzed lying on its side they are elsewhere once it is upright.
	if score == nil || fileChanged(score, info) || analyzedSideways(path, score.Provider) {
		return found, nil
	}
	found.file = info
	for i := range detections {
		d := &detections[i]
		person := 0
		if d.ClusterID != nil {
			person = int(*d.ClusterID)
		}
		found.boxes = append(found.boxes, image.Rect(d.BboxX, d.BboxY, d.BboxX+d.BboxW, d.BboxY+d.BboxH))
		found.people = append(found.people, person)
		found.eyes = append(found.eyes, eyesVerdict(d.EyeBlink))
	}
	return found, nil
}

// replaceFaceRead ends the cutting of faces before, and remembers how to end this one.
func (a *App) replaceFaceRead(cancel context.CancelFunc) {
	a.infoMu.Lock()
	defer a.infoMu.Unlock()
	if a.faceCancel != nil {
		a.faceCancel()
	}
	a.faceCancel = cancel
}
