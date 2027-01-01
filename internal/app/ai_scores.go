package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/raw"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"fmt"
	"os"
	"slices"
)

// The overall score is worked out whenever scores are read. The stored one was
// made before the photo was described and with the weights of that time.

// aiScore returns the score of a photo with its current overall score, or nil if
// the photo was not analysed.
func (a *App) aiScore(photoPath string) (*storage.AIScore, error) {
	score, err := a.store.GetAIScore(photoPath)
	if err != nil || score == nil {
		return nil, err
	}
	setOverallScore(score, a.scoreWeights())
	return score, nil
}

// aiScoresForFolder returns the scores of a folder with their current overall scores.
func (a *App) aiScoresForFolder(folderPath string) ([]storage.AIScore, error) {
	scores, err := a.store.GetAIScoresForFolder(folderPath)
	if err != nil {
		return nil, err
	}
	weights := a.scoreWeights()
	for i := range scores {
		setOverallScore(&scores[i], weights)
	}
	return scores, nil
}

// comparableScores returns the overall scores of photos that compete with each
// other, by path. A description usually lowers the score of a sharp photo, so what
// the description model says only counts if it has described all of them. A photo
// that was described but never measured has no score that compares with a
// measured one, so it is left out where there is one.
func (a *App) comparableScores(photoPaths []string) map[string]float64 {
	var scores []*storage.AIScore
	for _, path := range photoPaths {
		score, err := a.store.GetAIScore(path)
		if err != nil {
			logger.Log.Warn("app: failed to load AI score", "path", path, "error", err)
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

	weights := a.scoreWeights()
	overall := make(map[string]float64, len(scores))
	for _, score := range scores {
		if !allDescribed {
			score.AestheticScore, score.CompositionScore = 0, 0
		}
		setOverallScore(score, weights)
		overall[score.PhotoPath] = score.OverallScore
	}
	logger.Log.Debug("app: AI scores for a group", "photos", len(photoPaths), "scored", len(scores), "descriptions", allDescribed)
	return overall
}

// bestPhoto returns the photo with the highest overall score.
func (a *App) bestPhoto(photos []model.Photo) (path string, best float64) {
	for i := range photos {
		score, err := a.aiScore(photos[i].Path)
		if err != nil {
			logger.Log.Warn("app: failed to load AI score", "path", photos[i].Path, "error", err)
			continue
		}
		if score != nil && score.OverallScore > best {
			path, best = photos[i].Path, score.OverallScore
		}
	}
	return path, best
}

// localScoring reports whether the models of this computer can score photos.
func (a *App) localScoring() bool {
	return a.registry != nil && a.registry.Available()
}

// unmeasured reports whether a row holds no result at all: it was stored for a
// photo that a provider describes where the models of this computer can't work.
// Its provider is not that of any model, so such a photo is analyzed once the
// models can.
func unmeasured(s *storage.AIScore) bool {
	return (s.Provider == "" || s.Provider == unmeasuredTurned) && s.OverallScore == 0 &&
		s.AestheticScore == 0 && s.CompositionScore == 0 && s.SharpnessScore == 0 && s.FaceCount == 0
}

// neverMeasured reports whether the models of this computer never looked at the
// photo of a stored row. It may still have the numbers of a description.
func neverMeasured(s *storage.AIScore) bool {
	return s.OverallScore == 0 && s.SharpnessScore == 0 && s.FaceCount == 0 &&
		(s.Provider == "" || s.Provider == unmeasuredTurned)
}

// unmeasuredTurned is the provider of such a row for a turned RAW photo. As after
// MarkAIScoresOutdated, it keeps the later analysis from dropping the
// description as one of a sideways reading.
const unmeasuredTurned = "outdated:" + uprightMark

// staleMeasurement reports whether a row has results of the file as it was
// before it was changed. Only the models of this computer may replace it.
func staleMeasurement(s *storage.AIScore, info os.FileInfo) bool {
	if s == nil || !fileChanged(s, info) {
		return false
	}
	// The join gives a row the description's numbers, which are not its own.
	return s.SharpnessScore != 0 || s.FaceCount != 0 || s.Provider != "" && s.Provider != unmeasuredTurned
}

// ensureScoreRow gives a photo the row that its description hangs on, where the
// models of this computer can't make one. It never replaces a result.
func (a *App) ensureScoreRow(by trace.By, photoPath string) error {
	info, err := os.Stat(photoPath)
	if err != nil {
		return fmt.Errorf("failed to look up photo: %w", err)
	}
	earlier, err := a.dropOutdatedDescription(by, photoPath, info)
	if err != nil {
		return err
	}
	if earlier != nil && !fileChanged(earlier, info) {
		return nil
	}
	if staleMeasurement(earlier, info) {
		return fmt.Errorf("the photo was changed since it was analyzed: %s", photoPath)
	}
	provider := ""
	if raw.IsTurned(photoPath) {
		provider = unmeasuredTurned
	}
	if err := a.store.SaveAIScore(by, &storage.AIScore{
		PhotoPath: photoPath, Provider: provider, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
	}); err != nil {
		return fmt.Errorf("failed to store the row of a photo: %w", err)
	}
	return nil
}

func (a *App) scoreWeights() scoring.ScoreWeights {
	if a.pipeline == nil {
		return scoring.DefaultWeights()
	}
	return a.pipeline.Weights()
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
