package analysis

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"os"
	"slices"
	"strings"
)

// The overall score is worked out whenever scores are read. The stored one was
// made before the photo was described and with the weights of that time.

// Score returns the score of a photo with its current overall score, or nil if
// the photo was not analysed.
func (s *Service) Score(photoPath string) (*storage.AIScore, error) {
	score, err := s.store.GetAIScore(photoPath)
	if err != nil || score == nil {
		return nil, err
	}
	setOverallScore(score, s.weights())
	return score, nil
}

// FolderScores returns the scores of a folder with their current overall scores.
func (s *Service) FolderScores(folderPath string) ([]storage.AIScore, error) {
	scores, err := s.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return nil, err
	}
	weights := s.weights()
	for i := range scores {
		setOverallScore(&scores[i], weights)
	}
	return scores, nil
}

// ComparableScores returns the overall scores of photos that compete with each
// other, by path. A description usually lowers the score of a sharp photo, so what
// the description model says only counts if it has described all of them. A photo
// that was described but never measured has no score that compares with a
// measured one, so it is left out where there is one.
func (s *Service) ComparableScores(photoPaths []string) map[string]float64 {
	var scores []*storage.AIScore
	for _, path := range photoPaths {
		score, err := s.store.GetAIScore(path)
		if err != nil {
			logger.Log.Warn("analysis: failed to load AI score", "path", path, "error", err)
			continue
		}
		if score != nil {
			scores = append(scores, score)
		}
	}
	if slices.ContainsFunc(scores, func(s *storage.AIScore) bool { return !neverMeasured(s) }) {
		scores = slices.DeleteFunc(scores, neverMeasured)
	}

	allDescribed := true
	for _, score := range scores {
		if score.AestheticScore <= 0 || score.CompositionScore <= 0 {
			allDescribed = false
		}
	}

	weights := s.weights()
	overall := make(map[string]float64, len(scores))
	for _, score := range scores {
		if !allDescribed {
			score.AestheticScore, score.CompositionScore = 0, 0
		}
		setOverallScore(score, weights)
		overall[score.PhotoPath] = score.OverallScore
	}
	logger.Log.Debug("analysis: AI scores for a group", "photos", len(photoPaths), "scored", len(scores), "descriptions", allDescribed)
	return overall
}

// BestPhoto returns the photo with the highest overall score.
func (s *Service) BestPhoto(photos []model.Photo) (path string, best float64) {
	for i := range photos {
		score, err := s.Score(photos[i].Path)
		if err != nil {
			logger.Log.Warn("analysis: failed to load AI score", "path", photos[i].Path, "error", err)
			continue
		}
		if score != nil && score.OverallScore > best {
			path, best = photos[i].Path, score.OverallScore
		}
	}
	return path, best
}

// Unmeasured reports whether a row holds no result at all: it was stored for a
// photo that a provider describes where the models of this computer can't work.
// Its provider is not that of any model, so such a photo is analyzed once the
// models can.
func Unmeasured(s *storage.AIScore) bool {
	return (s.Provider == "" || s.Provider == UnmeasuredTurned) && s.OverallScore == 0 &&
		s.AestheticScore == 0 && s.CompositionScore == 0 && s.SharpnessScore == 0 && s.FaceCount == 0
}

// neverMeasured reports whether the models of this computer never looked at the
// photo of a stored row. It may still have the numbers of a description.
func neverMeasured(s *storage.AIScore) bool {
	return s.OverallScore == 0 && s.SharpnessScore == 0 && s.FaceCount == 0 &&
		(s.Provider == "" || s.Provider == UnmeasuredTurned)
}

// UnmeasuredTurned is the provider of such a row for a turned RAW photo. As after
// MarkAIScoresOutdated, it keeps the later analysis from dropping the
// description as one of a sideways reading.
const UnmeasuredTurned = "outdated:" + UprightMark

// StaleMeasurement reports whether a row has results of the file as it was
// before it was changed. Only the models of this computer may replace it.
func StaleMeasurement(s *storage.AIScore, info os.FileInfo) bool {
	if s == nil || !FileChanged(s, info) {
		return false
	}
	// The join gives a row the description's numbers, which are not its own.
	return s.SharpnessScore != 0 || s.FaceCount != 0 || s.Provider != "" && s.Provider != UnmeasuredTurned
}

func setOverallScore(score *storage.AIScore, weights scoring.ScoreWeights) {
	overall := scoring.CompositeScore{
		AestheticScore: score.AestheticScore,
		SharpnessScore: score.SharpnessScore,
		FaceCount:      score.FaceCount,
		BestFaceSharp:  score.BestFaceSharpness,
		VLMComposition: score.CompositionScore,
	}.OverallScore(weights)
	// Very old rows only have the overall score.
	if overall > 0 {
		score.OverallScore = overall
	}
}

// UprightMark ends the provider of a score made from a turned RAW photo that was
// read upright.
const UprightMark = "+upright"

// AnalyzedSideways reports whether a score was made before the photo's
// orientation was applied.
func AnalyzedSideways(photoPath, provider string) bool {
	return !strings.HasSuffix(provider, UprightMark) && raw.IsTurned(photoPath)
}

// FileChanged reports whether a photo is not the file that was analysed. A date
// after the analysis is not enough to tell, because a different photo that was
// copied over this one can be older.
func FileChanged(score *storage.AIScore, info os.FileInfo) bool {
	if score.FileModified == 0 {
		return info.ModTime().After(score.ScoredAt)
	}
	return score.FileSize != info.Size() || score.FileModified != info.ModTime().UnixNano()
}
