package analysis

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
	"slices"
)

// AIResults contains the complete AI analysis results for a folder.
type AIResults struct {
	Scores   []storage.AIScore     `json:"scores"`
	Clusters []storage.FaceCluster `json:"clusters"`
	// HiddenClusters are the people that the user hid. They can be shown again.
	HiddenClusters []storage.FaceCluster `json:"hiddenClusters"`
	// Undescribed lists the scored photos that the next analysis would describe. It
	// lets the window offer to continue a run that was paused before a restart.
	Undescribed []string `json:"undescribed"`
}

// PhotoAIScore contains the AI score and face details for a single photo.
type PhotoAIScore struct {
	Score      *storage.AIScore        `json:"score"`
	Detections []storage.FaceDetection `json:"detections"`
}

// Results returns all AI scores and face clusters for a folder.
func (s *Service) Results(folderPath string) (*AIResults, error) {
	logger.Log.Debug("app: getting AI results", "folder", folderPath)

	found, err := s.FolderScores(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get AI scores: %w", err)
	}
	// A photo that only waits for its description has no score to show.
	scores := slices.DeleteFunc(found, func(score storage.AIScore) bool { return Unmeasured(&score) })

	people, err := s.store.GetAllFaceClusters(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get face clusters: %w", err)
	}

	photos, err := s.store.GetFaceClusterPhotos(folderPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get photos of face clusters: %w", err)
	}
	var clusters, hidden []storage.FaceCluster
	for i := range people {
		person := people[i]
		person.PhotoPaths = photos[person.ID]
		person.PhotoCount = len(person.PhotoPaths)
		if person.Hidden {
			hidden = append(hidden, person)
		} else {
			clusters = append(clusters, person)
		}
	}

	logger.Log.Debug("app: AI results loaded",
		"folder", folderPath,
		"scoreCount", len(scores),
		"clusterCount", len(clusters),
		"hiddenCount", len(hidden),
	)

	return &AIResults{Scores: scores, Clusters: clusters, HiddenClusters: hidden, Undescribed: s.undescribed(folderPath)}, nil
}

// PhotoScore returns the AI score and face detections for a single photo.
func (s *Service) PhotoScore(photoPath string) (*PhotoAIScore, error) {
	logger.Log.Debug("app: getting photo AI score", "path", photoPath)

	score, err := s.Score(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get AI score: %w", err)
	}

	detections, err := s.store.GetFaceDetections(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get face detections: %w", err)
	}

	// Face boxes found before the photo was turned upright would sit in the wrong
	// places. Analysing the folder again finds them anew.
	if existing, err := s.store.GetAIScore(photoPath); err == nil && existing != nil && AnalyzedSideways(photoPath, existing.Provider) {
		logger.Log.Debug("app: hiding face boxes from a sideways analysis", "path", photoPath)
		detections = nil
	}

	return &PhotoAIScore{Score: score, Detections: detections}, nil
}

// RenamePerson updates the label for a face cluster.
func (s *Service) RenamePerson(clusterID int, label string) error {
	logger.Log.Info("app: renaming face cluster", "clusterID", clusterID, "label", label)
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	return s.store.RenameFaceCluster(by, int64(clusterID), label)
}

// MergePeople merges sourceID into targetID.
func (s *Service) MergePeople(sourceID, targetID int) error {
	logger.Log.Info("app: merging face clusters", "source", sourceID, "target", targetID)
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	return s.store.MergeFaceClusters(by, int64(sourceID), int64(targetID))
}

// LatestMerge returns the merge of a folder that UndoMerge would take back.
func (s *Service) LatestMerge(folderPath string) (into int64, label string, err error) {
	return s.store.LatestFaceMerge(folderPath)
}

// UndoMerge takes back the latest merge into a person.
func (s *Service) UndoMerge(targetID int) error {
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	folder, err := s.store.UndoFaceMerge(by, int64(targetID))
	if err != nil {
		return err
	}
	// Rankings made for the two as one no longer match either.
	s.RemoveOutdatedRankings(by, folder)
	return nil
}

// HidePerson sets the hidden flag on a cluster.
func (s *Service) HidePerson(clusterID int, hidden bool) error {
	logger.Log.Info("app: hiding face cluster", "clusterID", clusterID, "hidden", hidden)
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	return s.store.HideFaceCluster(by, int64(clusterID), hidden)
}

// Rankings returns all VLM ranking groups for a folder.
//
// Rankings of people who were hidden or merged into someone else are left out.
func (s *Service) Rankings(folderPath string) ([]storage.VLMRankingGroupRow, error) {
	rankings, err := s.store.GetVLMRankingsForFolder(folderPath)
	if err != nil {
		return nil, fmt.Errorf("load rankings: %w", err)
	}
	people, err := s.store.GetFaceClusters(folderPath)
	if err != nil {
		return nil, fmt.Errorf("load people for rankings: %w", err)
	}
	return slices.DeleteFunc(rankings, func(ranking storage.VLMRankingGroupRow) bool {
		if len(ranking.Rankings) == 0 {
			return true // The model could not rank them.
		}
		return !slices.ContainsFunc(people, func(person storage.FaceCluster) bool {
			return person.Label == ranking.GroupLabel
		})
	}), nil
}
