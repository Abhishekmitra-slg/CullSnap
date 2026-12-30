package app

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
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
