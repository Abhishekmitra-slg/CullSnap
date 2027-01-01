package app

import (
	"context"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"fmt"
	"image"
	"os"
	"slices"

	"github.com/disintegration/imaging"
)

// scoringWidth is the width of the copy on which sharpness is measured. Face
// boxes are stored in its coordinates, which the viewer relies on.
const scoringWidth = 300

// loadPhotoForScoring returns a small copy of the photo to measure sharpness on
// and a larger one to find and recognise people in. Both are the thumbnail when
// the photo itself cannot be read.
func (a *App) loadPhotoForScoring(ctx context.Context, photoPath string) (img, detail image.Image, err error) {
	if a.thumbCache != nil {
		detail, err = a.thumbCache.LoadForAnalysis(ctx, photoPath)
		if err == nil {
			return imaging.Resize(detail, scoringWidth, 0, imaging.Box), detail, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err() // stopped: the thumbnail is no substitute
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

// similarFaces returns the earlier faces that look like the same person.
func similarFaces(embedding []float32, previous []storage.FaceDetection) []storage.FaceDetection {
	var similar []storage.FaceDetection
	for i := range previous {
		if scoring.CosineSim(embedding, bytesToFloat32Slice(previous[i].Embedding)) >= scoring.DefaultClusterThreshold {
			similar = append(similar, previous[i])
		}
	}
	return similar
}

// mostSimilarPerson returns the person of the earlier face that looks most like
// this one, or nil if none looks like the same person.
func mostSimilarPerson(embedding []float32, previous []storage.FaceDetection) *int64 {
	var person *int64
	best := scoring.DefaultClusterThreshold
	for i := range previous {
		face := &previous[i]
		if face.ClusterID == nil {
			continue
		}
		if sim := scoring.CosineSim(embedding, bytesToFloat32Slice(face.Embedding)); sim >= best {
			best, person = sim, face.ClusterID
		}
	}
	return person
}

// runFaceClustering groups the stored faces of a folder by person and saves the
// result. It returns the number of people.
func (a *App) runFaceClustering(by trace.By, folderPath string) int {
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
	for i := range scores {
		score := &scores[i]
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

	people := make([]storage.PersonFaces, 0, len(groups))
	for _, group := range groups {
		people = append(people, personFromGroup(folderPath, group, overall))
	}
	if err := a.store.ReplaceFaceClusters(by, folderPath, people); err != nil {
		logger.Log.Warn("app: clustering: failed to save people", "error", err)
		return 0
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

// personFromGroup prepares one person for storage. The photo with the best score
// represents them.
func personFromGroup(folderPath string, group faceGroup, overall map[string]float64) storage.PersonFaces {
	photos := make(map[string]bool)
	person := storage.PersonFaces{FaceCluster: storage.FaceCluster{
		FolderPath: folderPath, Label: group.label, Hidden: group.hidden,
	}}
	for _, face := range group.faces {
		photos[face.PhotoPath] = true
		person.DetectionIDs = append(person.DetectionIDs, face.DetectionID)
		if person.RepresentativePath == "" || overall[face.PhotoPath] > overall[person.RepresentativePath] {
			person.RepresentativePath = face.PhotoPath
		}
	}
	person.PhotoCount = len(photos)
	return person
}

// rankingMatches reports whether a ranking is about the photos in which a person
// appears now. The model may leave a photo out, so the count tells about additions.
func rankingMatches(ranking *storage.VLMRankingGroupRow, person *storage.FaceCluster, photos []string) bool {
	if ranking.GroupLabel != person.Label || ranking.PhotoCount != len(photos) {
		return false
	}
	for i := range ranking.Rankings {
		if !slices.Contains(photos, ranking.Rankings[i].PhotoPath) {
			return false
		}
	}
	return true
}

// removeOutdatedRankings deletes the rankings that no longer match a person, for
// example after a merge or when photos were added. It returns how many there were.
// The rankings of hidden people stay, for when they are shown again.
func (a *App) removeOutdatedRankings(by trace.By, folderPath string) int {
	rankings, err := a.store.GetVLMRankingsForFolder(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to load rankings", "folder", folderPath, "error", err)
		return 0
	}
	people, err := a.store.GetAllFaceClusters(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to load people for rankings", "folder", folderPath, "error", err)
		return 0
	}
	photosOf, err := a.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		logger.Log.Warn("app: failed to load photos of people for rankings", "folder", folderPath, "error", err)
		return 0
	}

	removed := 0
	for i := range rankings {
		if slices.ContainsFunc(people, func(person storage.FaceCluster) bool {
			return rankingMatches(&rankings[i], &person, photosOf[person.ID])
		}) {
			continue
		}
		if err := a.store.DeleteVLMRanking(by, folderPath, rankings[i].GroupLabel); err != nil {
			logger.Log.Warn("app: failed to remove outdated ranking", "label", rankings[i].GroupLabel, "error", err)
			continue
		}
		removed++
	}
	logger.Log.Debug("app: removed outdated rankings", "folder", folderPath, "removed", removed)
	return removed
}
