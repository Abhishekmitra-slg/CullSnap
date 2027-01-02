package analysis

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

// FaceCrops returns the faces of one photo at its real pixels, the largest first,
// to judge whether the eyes are sharp. A newer call ends the one before, so that only
// the photo that is looked at is decoded.
func (s *Service) FaceCrops(ctx context.Context, path string) (faces []PhotoFace, err error) {
	// Also before the cache is looked at: faces of a closed folder are not handed out.
	if !s.pathAllowed(path) {
		return nil, fmt.Errorf("%s is not in a folder that is open", path)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.replaceFaceRead(cancel)
	return s.cutFaces(ctx, path)
}

// FaceCropsAlongside is FaceCrops for a reader that is not the window: it neither
// ends the window's read nor is ended by the next one. The caller has checked
// that it may see the file, which need not be in a folder that is open.
func (s *Service) FaceCropsAlongside(ctx context.Context, path string) ([]PhotoFace, error) {
	return s.cutFaces(ctx, path)
}

func (s *Service) cutFaces(ctx context.Context, path string) (faces []PhotoFace, err error) {
	faces = []PhotoFace{}
	stored, err := s.currentFaces(path)
	if err != nil || len(stored.boxes) == 0 {
		return faces, err
	}
	thumbs, source := s.thumbs(), s.fullPicture()
	if thumbs == nil || source == nil {
		return nil, errors.New("photos cannot be read")
	}
	key := strings.Join([]string{path, fmt.Sprint(stored.file.Size(), stored.file.ModTime().UnixNano()), raw.PreviewVersion, strconv.Itoa(heic.ConversionVersion)}, "\x00")
	var closed []int // Info counts them, so each has to be in the list
	for i, eyes := range stored.eyes {
		if eyes == EyesMayBeClosed {
			closed = append(closed, i)
		}
	}
	crops, err := cullImage.FaceCrops(ctx, thumbs.CacheDir(), key, stored.boxes, ScoringWidth, func() (io.ReadSeekCloser, error) {
		return source(path)
	}, closed...)
	if errors.Is(err, context.Canceled) {
		logger.Log.Debug("analysis: faces of a photo that was left", "path", path)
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
			// Both are measured in the copy that is ScoringWidth wide.
			X: float64(box.Min.X+box.Max.X) / 2 / ScoringWidth,
			Y: float64(box.Min.Y+box.Max.Y) / 2 / ScoringWidth,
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
func (s *Service) currentFaces(path string) (found storedFaces, err error) {
	detections, err := s.store.GetFaceDetections(path)
	if err != nil || len(detections) == 0 {
		return found, err
	}
	score, err := s.store.GetAIScore(path)
	if err != nil {
		return found, fmt.Errorf("failed to load the score: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return found, fmt.Errorf("failed to read the photo: %w", err)
	}
	// Someone else could be at those places in a changed file, and in a photo that was
	// analyzed lying on its side they are elsewhere once it is upright.
	if score == nil || FileChanged(score, info) || AnalyzedSideways(path, score.Provider) {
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
		found.eyes = append(found.eyes, EyesVerdict(d.EyeBlink))
	}
	return found, nil
}

// replaceFaceRead ends the cutting of faces before, and remembers how to end this one.
func (s *Service) replaceFaceRead(cancel context.CancelFunc) {
	s.faceMu.Lock()
	defer s.faceMu.Unlock()
	if s.faceCancel != nil {
		s.faceCancel()
	}
	s.faceCancel = cancel
}
