package scoring

// ScoreWeights holds the per-metric weighting factors used to blend
// individual quality scores into a single overall score for an image.
//
// The four fields correspond to:
//   - Aesthetic:   visual appeal, judged by the photo description model
//   - Sharpness:   global image sharpness
//   - Face:        sharpness of the best detected face crop
//   - Composition: composition, judged by the photo description model
//
// Weights are stored in [0, 1] and are expected to sum to 1.0.  Use
// Normalize to enforce that invariant after user edits.
type ScoreWeights struct {
	Aesthetic   float64 `json:"aesthetic"`   // default 0.30
	Sharpness   float64 `json:"sharpness"`   // default 0.20
	Face        float64 `json:"face"`        // default 0.20
	Composition float64 `json:"composition"` // default 0.30
}

// DefaultWeights returns the recommended starting weights, which sum to 1.0.
func DefaultWeights() ScoreWeights {
	return ScoreWeights{
		Aesthetic:   0.30,
		Sharpness:   0.20,
		Face:        0.20,
		Composition: 0.30,
	}
}

// Normalize scales all weights so that they sum to 1.0.
// If all weights are zero, it returns equal weights.
func (w ScoreWeights) Normalize() ScoreWeights {
	sum := w.Aesthetic + w.Sharpness + w.Face + w.Composition
	if sum == 0 {
		return ScoreWeights{0.25, 0.25, 0.25, 0.25}
	}
	return ScoreWeights{
		Aesthetic:   w.Aesthetic / sum,
		Sharpness:   w.Sharpness / sum,
		Face:        w.Face / sum,
		Composition: w.Composition / sum,
	}
}

// Apply returns the weighted average of the scores in cs that were measured, from
// 0 to 1. Most photos lack some of them: not every photo has a face, and the
// photo description model is optional. Counting those as 0 would keep even a
// perfect photo from a good score.
//
// A score of 0 means that it was not measured, because sharpness is always above 0
// and a photo that the description model rates at exactly 0 is not worth telling
// apart. If only scores with a weight of 0 were measured, they count equally.
// If nothing was measured, the result is 0.
func (w ScoreWeights) Apply(cs CompositeScore) float64 {
	parts := []struct{ score, weight float64 }{
		{cs.AestheticScore, w.Aesthetic},
		{cs.SharpnessScore, w.Sharpness},
		{cs.VLMComposition, w.Composition},
	}
	if cs.FaceCount > 0 {
		parts = append(parts, struct{ score, weight float64 }{cs.BestFaceSharp, w.Face})
	}

	var weighted, weights, sum, measured float64
	for _, part := range parts {
		if part.score <= 0 {
			continue
		}
		score := clamp01(part.score)
		weighted += part.weight * score
		weights += part.weight
		sum += score
		measured++
	}
	switch {
	case weights > 0:
		return clamp01(weighted / weights)
	case measured > 0:
		return sum / measured
	default:
		return 0
	}
}

// clamp01 returns v clamped to the closed interval [0, 1].
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
