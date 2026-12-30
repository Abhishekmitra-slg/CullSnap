package app

import (
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"fmt"
	"image"
	"os"

	"github.com/disintegration/imaging"
)

// scoringWidth is the width of the copy on which sharpness is measured. Face
// boxes are stored in its coordinates, which the viewer relies on.
const scoringWidth = 300

// loadPhotoForScoring returns a small copy of the photo to measure sharpness on
// and a larger one to find and recognise people in. Both are the thumbnail when
// the photo itself cannot be read.
func (a *App) loadPhotoForScoring(photoPath string) (img, detail image.Image, err error) {
	if a.thumbCache != nil {
		detail, err = a.thumbCache.LoadForAnalysis(photoPath)
		if err == nil {
			return imaging.Resize(detail, scoringWidth, 0, imaging.Box), detail, nil
		}
		logger.Log.Warn("app: using the thumbnail for scoring", "path", photoPath, "error", err)
	}

	f, err := a.openThumbnailOrPhoto(photoPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck // read-only
	decoded, err := cullImage.Decode(f)
	if err != nil {
		return nil, nil, fmt.Errorf("decode image: %w", err)
	}
	img = imaging.Resize(decoded, scoringWidth, 0, imaging.Box)
	return img, img, nil
}

// openThumbnailOrPhoto opens a photo file for scoring, preferring the cached thumbnail.
func (a *App) openThumbnailOrPhoto(photoPath string) (*os.File, error) {
	// Try the thumbnail cache first — it's a 300px JPEG that's fast to decode
	// and already handles RAW/HEIC conversion.
	if a.thumbCache != nil {
		info, err := os.Stat(photoPath)
		if err == nil {
			thumbPath := a.thumbCache.GetCachedPath(photoPath, info.ModTime())
			if thumbPath != "" {
				f, readErr := os.Open(thumbPath) //nolint:gosec // trusted internal path
				if readErr == nil {
					logger.Log.Debug("app: scoring from cached thumbnail", "path", photoPath)
					return f, nil
				}
			}
		}
	}

	// Fallback: read the original file.
	f, err := os.Open(photoPath) //nolint:gosec // trusted internal path
	if err != nil {
		return nil, err
	}

	logger.Log.Debug("app: scoring from original file", "path", photoPath)
	return f, nil
}

// minSameFaceOverlap is the share of their joint area that two boxes have in common
// if they mark the same face. Detectors draw boxes a little differently.
const minSameFaceOverlap = 0.4

// earlierPerson returns the person that a face belonged to when the photo was last
// analysed, or nil. This is how names, merges and hidden people carry over.
func earlierPerson(box image.Rectangle, previous []storage.FaceDetection) *int64 {
	area := func(r image.Rectangle) float64 { return float64(r.Dx()) * float64(r.Dy()) }
	var person *int64
	best := minSameFaceOverlap
	for i := range previous {
		face := &previous[i]
		if face.ClusterID == nil {
			continue
		}
		earlier := image.Rect(face.BboxX, face.BboxY, face.BboxX+face.BboxW, face.BboxY+face.BboxH)
		common := area(box.Intersect(earlier))
		if common == 0 {
			continue
		}
		if overlap := common / (area(box) + area(earlier) - common); overlap >= best {
			best, person = overlap, face.ClusterID
		}
	}
	return person
}

// runFaceClustering groups the stored faces of a folder by person and saves the
// result. It returns the number of people.
func (a *App) runFaceClustering(folderPath string) int {
	scores, err := a.aiScoresForFolder(folderPath)
	if err != nil {
		logger.Log.Warn("app: clustering: failed to load scores", "error", err)
		return 0
	}
	previous, err := a.store.GetAllFaceClusters(folderPath)
	if err != nil {
		// Going on would delete the names that the user gave.
		logger.Log.Warn("app: clustering: failed to load earlier groups", "error", err)
		return 0
	}

	overall := make(map[string]float64, len(scores))
	previousOf := make(map[int64]int64)
	var embeddings []scoring.FaceEmbedding
	for _, score := range scores {
		overall[score.PhotoPath] = score.OverallScore
		detections, detErr := a.store.GetFaceDetections(score.PhotoPath)
		if detErr != nil {
			// Going on would drop the people who are only in this photo.
			logger.Log.Warn("app: clustering: failed to load faces", "path", score.PhotoPath, "error", detErr)
			return 0
		}
		for _, det := range detections {
			embedding := bytesToFloat32Slice(det.Embedding)
			if len(embedding) == 0 {
				continue
			}
			if det.ClusterID != nil {
				previousOf[det.ID] = *det.ClusterID
			}
			embeddings = append(embeddings, scoring.FaceEmbedding{
				PhotoPath:   det.PhotoPath,
				DetectionID: det.ID,
				Embedding:   embedding,
			})
		}
	}

	logger.Log.Info("app: clustering faces", "embeddings", len(embeddings), "folder", folderPath)
	groups := nameFaceGroups(
		scoring.ClusterFacesAgglomerative(embeddings, scoring.DefaultClusterThreshold), previous, previousOf)

	if err := a.store.DeleteFaceClustersForFolder(folderPath); err != nil {
		logger.Log.Warn("app: clustering: failed to delete old clusters", "error", err)
		return 0
	}
	for _, group := range groups {
		a.saveFaceGroup(folderPath, group, overall)
	}

	logger.Log.Info("app: clustering complete", "clusters", len(groups), "folder", folderPath)
	return len(groups)
}

// faceGroup is one person found in a folder.
type faceGroup struct {
	label  string
	hidden bool
	faces  []scoring.FaceEmbedding
}

// nameFaceGroups gives each group a label. A group takes over the label of the
// earlier group that most of its faces were in, so names, hidden people and
// merges made by the user survive when a folder is analysed again. Groups that
// continue the same earlier group are joined.
func nameFaceGroups(clusters []scoring.FaceClusterResult, previous []storage.FaceCluster, previousOf map[int64]int64) []faceGroup {
	earlier := make(map[int64]storage.FaceCluster, len(previous))
	taken := make(map[string]bool, len(previous))
	for _, cluster := range previous {
		earlier[cluster.ID] = cluster
		taken[cluster.Label] = true
	}

	var groups []faceGroup
	continued := make(map[int64]int) // earlier cluster ID to index in groups
	number := 0
	for _, cluster := range clusters {
		votes := make(map[int64]int)
		best := int64(-1)
		for _, face := range cluster.Faces {
			id, ok := previousOf[face.DetectionID]
			if _, known := earlier[id]; !ok || !known {
				continue
			}
			votes[id]++
			if best < 0 || votes[id] > votes[best] {
				best = id
			}
		}

		if best >= 0 {
			if i, ok := continued[best]; ok {
				groups[i].faces = append(groups[i].faces, cluster.Faces...)
				continue
			}
			continued[best] = len(groups)
			groups = append(groups, faceGroup{
				label: earlier[best].Label, hidden: earlier[best].Hidden, faces: cluster.Faces,
			})
			continue
		}

		number++
		for taken[fmt.Sprintf("Person %d", number)] {
			number++
		}
		groups = append(groups, faceGroup{label: fmt.Sprintf("Person %d", number), faces: cluster.Faces})
	}
	return groups
}

// saveFaceGroup stores one person. The photo with the best score represents them.
func (a *App) saveFaceGroup(folderPath string, group faceGroup, overall map[string]float64) {
	photos := make(map[string]bool)
	representative := ""
	for _, face := range group.faces {
		photos[face.PhotoPath] = true
		if representative == "" || overall[face.PhotoPath] > overall[representative] {
			representative = face.PhotoPath
		}
	}

	id, err := a.store.SaveFaceCluster(&storage.FaceCluster{
		FolderPath:         folderPath,
		Label:              group.label,
		RepresentativePath: representative,
		PhotoCount:         len(photos),
	})
	if err != nil {
		logger.Log.Warn("app: clustering: failed to save cluster", "error", err)
		return
	}
	if group.hidden {
		if err := a.store.HideFaceCluster(id, true); err != nil {
			logger.Log.Warn("app: clustering: failed to hide cluster", "error", err)
		}
	}
	for _, face := range group.faces {
		if err := a.store.AssignFaceToCluster(face.DetectionID, id); err != nil {
			logger.Log.Warn("app: clustering: failed to assign face", "error", err)
		}
	}
}
