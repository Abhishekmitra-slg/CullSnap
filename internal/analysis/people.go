package analysis

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"slices"
)

// ScoringWidth is the width of the copy on which sharpness is measured. Face
// boxes are stored in its coordinates, which the viewer relies on.
const ScoringWidth = 300

// minSameFaceOverlap is the share of their joint area that two boxes have in common
// if they mark the same face. Detectors draw boxes a little differently.
const minSameFaceOverlap = 0.4

// EarlierPerson returns the person that a face belonged to when the photo was last
// analysed, or nil. This is how names, merges and hidden people carry over.
func EarlierPerson(box image.Rectangle, previous []storage.FaceDetection) *int64 {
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

// SimilarFaces returns the earlier faces that look like the same person.
func SimilarFaces(embedding []float32, previous []storage.FaceDetection) []storage.FaceDetection {
	var similar []storage.FaceDetection
	for i := range previous {
		if scoring.CosineSim(embedding, Embedding(previous[i].Embedding)) >= scoring.DefaultClusterThreshold {
			similar = append(similar, previous[i])
		}
	}
	return similar
}

// MostSimilarPerson returns the person of the earlier face that looks most like
// this one, or nil if none looks like the same person.
func MostSimilarPerson(embedding []float32, previous []storage.FaceDetection) *int64 {
	var person *int64
	best := scoring.DefaultClusterThreshold
	for i := range previous {
		face := &previous[i]
		if face.ClusterID == nil {
			continue
		}
		if sim := scoring.CosineSim(embedding, Embedding(face.Embedding)); sim >= best {
			best, person = sim, face.ClusterID
		}
	}
	return person
}

// ClusterFaces groups the stored faces of a folder by person and saves the
// result. It returns the number of people.
func (s *Service) ClusterFaces(by trace.By, folderPath string) int {
	scores, err := s.FolderScores(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: clustering: failed to load scores", "error", err)
		return 0
	}
	previous, err := s.store.GetAllFaceClusters(folderPath)
	if err != nil {
		// Going on would delete the names that the user gave.
		logger.Log.Warn("analysis: clustering: failed to load earlier groups", "error", err)
		return 0
	}

	overall := make(map[string]float64, len(scores))
	previousOf := make(map[int64]int64)
	var embeddings []scoring.FaceEmbedding
	for i := range scores {
		score := &scores[i]
		overall[score.PhotoPath] = score.OverallScore
		detections, detErr := s.store.GetFaceDetections(score.PhotoPath)
		if detErr != nil {
			// Going on would drop the people who are only in this photo.
			logger.Log.Warn("analysis: clustering: failed to load faces", "path", score.PhotoPath, "error", detErr)
			return 0
		}
		for _, det := range detections {
			embedding := Embedding(det.Embedding)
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

	logger.Log.Info("analysis: clustering faces", "embeddings", len(embeddings), "folder", folderPath)
	groups := nameFaceGroups(
		scoring.ClusterFacesAgglomerative(embeddings, scoring.DefaultClusterThreshold), previous, previousOf)

	people := make([]storage.PersonFaces, 0, len(groups))
	for _, group := range groups {
		people = append(people, personFromGroup(folderPath, group, overall))
	}
	if err := s.store.ReplaceFaceClusters(by, folderPath, people); err != nil {
		logger.Log.Warn("analysis: clustering: failed to save people", "error", err)
		return 0
	}

	logger.Log.Info("analysis: clustering complete", "clusters", len(groups), "folder", folderPath)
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

// RankingMatches reports whether a ranking is about the photos in which a person
// appears now. The model may leave a photo out, so the count tells about additions.
func RankingMatches(ranking *storage.VLMRankingGroupRow, person *storage.FaceCluster, photos []string) bool {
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

// RemoveOutdatedRankings deletes the rankings that no longer match a person, for
// example after a merge or when photos were added. It returns how many there were.
// The rankings of hidden people stay, for when they are shown again.
func (s *Service) RemoveOutdatedRankings(by trace.By, folderPath string) int {
	rankings, err := s.store.GetVLMRankingsForFolder(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to load rankings", "folder", folderPath, "error", err)
		return 0
	}
	people, err := s.store.GetAllFaceClusters(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to load people for rankings", "folder", folderPath, "error", err)
		return 0
	}
	photosOf, err := s.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to load photos of people for rankings", "folder", folderPath, "error", err)
		return 0
	}

	removed := 0
	for i := range rankings {
		if slices.ContainsFunc(people, func(person storage.FaceCluster) bool {
			return RankingMatches(&rankings[i], &person, photosOf[person.ID])
		}) {
			continue
		}
		if err := s.store.DeleteVLMRanking(by, folderPath, rankings[i].GroupLabel); err != nil {
			logger.Log.Warn("analysis: failed to remove outdated ranking", "label", rankings[i].GroupLabel, "error", err)
			continue
		}
		removed++
	}
	logger.Log.Debug("analysis: removed outdated rankings", "folder", folderPath, "removed", removed)
	return removed
}

// Embedding reads a stored face embedding, little-endian floats, or nil if the
// bytes are not that.
func Embedding(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	fs := make([]float32, len(b)/4)
	for i := range fs {
		fs[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return fs
}
