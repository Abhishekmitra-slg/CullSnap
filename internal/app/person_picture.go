package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
	"image"
	"os"
	"slices"
)

// maxPictureTries limits how many photos are read for one picture, in case a whole
// folder cannot be read.
const maxPictureTries = 3

// GetPersonPicture returns the path of a picture that shows only the face of a
// person, or "" if there is none. A whole photo would not do, because several people
// can have the same group photo as their best one.
func (a *App) GetPersonPicture(clusterID int) (picture string, err error) {
	ctx, end, err := a.begin("picture of a person")
	if err != nil {
		return "", err
	}
	defer end(&err)
	if a.thumbCache == nil {
		return "", nil
	}
	faces, err := a.store.GetFaceDetectionsForCluster(int64(clusterID))
	if err != nil {
		return "", fmt.Errorf("load faces of person: %w", err)
	}
	// The largest face shows the most. The order of equal ones must not change, or
	// the picture would.
	slices.SortStableFunc(faces, func(x, y storage.FaceDetection) int {
		return y.BboxW*y.BboxH - x.BboxW*x.BboxH
	})

	tries := 0
	for i := range faces {
		face := &faces[i]
		info, err := os.Stat(face.PhotoPath)
		if err != nil {
			logger.Log.Debug("app: no picture from missing photo", "path", face.PhotoPath, "error", err)
			continue
		}
		score, err := a.store.GetAIScore(face.PhotoPath)
		if err != nil {
			return "", fmt.Errorf("load score: %w", err)
		}
		if score == nil || fileChanged(score, info) {
			continue // Someone else could be at this place by now.
		}
		if analyzedSideways(face.PhotoPath, score.Provider) {
			logger.Log.Debug("app: no picture from a sideways analysis", "path", face.PhotoPath)
			continue // The face is elsewhere in the upright photo.
		}
		if tries++; tries > maxPictureTries {
			break
		}
		box := image.Rect(face.BboxX, face.BboxY, face.BboxX+face.BboxW, face.BboxY+face.BboxH)
		picture, err := a.thumbCache.FacePicture(ctx, face.PhotoPath, info.ModTime(), box, scoringWidth)
		if err == nil {
			return picture, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		logger.Log.Warn("app: could not create a picture of a person", "person", clusterID, "path", face.PhotoPath, "error", err)
	}
	return "", nil
}
