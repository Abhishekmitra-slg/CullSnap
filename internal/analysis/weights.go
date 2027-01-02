package analysis

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/scoring"
	"fmt"
	"strconv"
)

// AIWeightsConfig exposes score weights to the frontend for the Settings UI.
type AIWeightsConfig struct {
	Aesthetic   float64 `json:"aesthetic"`
	Sharpness   float64 `json:"sharpness"`
	Face        float64 `json:"face"`
	Composition float64 `json:"composition"`
}

// ScoreWeights returns how the parts of a score are weighed now.
func (r *Runner) ScoreWeights() scoring.ScoreWeights {
	if r.pipeline == nil {
		return scoring.DefaultWeights()
	}
	return r.pipeline.Weights()
}

// ResetWeights goes back to the default weights, without saving them.
func (r *Runner) ResetWeights() {
	if r.pipeline != nil {
		r.pipeline.SetWeights(scoring.DefaultWeights())
	}
}

// Weights is ScoreWeights as the window shows them.
func (r *Runner) Weights() AIWeightsConfig {
	w := r.ScoreWeights()
	return AIWeightsConfig{
		Aesthetic:   w.Aesthetic,
		Sharpness:   w.Sharpness,
		Face:        w.Face,
		Composition: w.Composition,
	}
}

// SetWeights updates the score blending weights and persists them.
func (r *Runner) SetWeights(weights AIWeightsConfig) error {
	logger.Log.Info("analysis: setting AI weights",
		"aesthetic", weights.Aesthetic,
		"sharpness", weights.Sharpness,
		"face", weights.Face,
		"composition", weights.Composition,
	)
	sw := scoring.ScoreWeights{
		Aesthetic:   weights.Aesthetic,
		Sharpness:   weights.Sharpness,
		Face:        weights.Face,
		Composition: weights.Composition,
	}.Normalize()

	if r.pipeline != nil {
		r.pipeline.SetWeights(sw)
	}

	// Persist individual weights.
	for _, weight := range []struct {
		key   string
		value float64
	}{
		{"ai_weight_aesthetic", sw.Aesthetic},
		{"ai_weight_sharpness", sw.Sharpness},
		{"ai_weight_face", sw.Face},
		{"ai_weight_composition", sw.Composition},
	} {
		if err := r.store.SetConfig(weight.key, strconv.FormatFloat(weight.value, 'f', 4, 64)); err != nil {
			return fmt.Errorf("failed to save the score weights: %w", err)
		}
	}
	return nil
}

// loadWeights reads persisted weights from config KV and sets them on the pipeline.
func (r *Runner) loadWeights() {
	if r.pipeline == nil {
		return
	}
	w := scoring.DefaultWeights()
	if v, _ := r.store.GetConfig("ai_weight_aesthetic"); v != "" {
		w.Aesthetic, _ = strconv.ParseFloat(v, 64)
	}
	if v, _ := r.store.GetConfig("ai_weight_sharpness"); v != "" {
		w.Sharpness, _ = strconv.ParseFloat(v, 64)
	}
	if v, _ := r.store.GetConfig("ai_weight_face"); v != "" {
		w.Face, _ = strconv.ParseFloat(v, 64)
	}
	if compStr, _ := r.store.GetConfig("ai_weight_composition"); compStr != "" {
		if v, err := strconv.ParseFloat(compStr, 64); err == nil {
			w.Composition = v
		}
	}
	w = w.Normalize()
	r.pipeline.SetWeights(w)
	logger.Log.Debug("analysis: loaded AI weights",
		"aesthetic", w.Aesthetic,
		"sharpness", w.Sharpness,
		"face", w.Face,
		"composition", w.Composition,
	)
}
