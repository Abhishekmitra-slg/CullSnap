package vlm

import "context"

// Describer describes and ranks photos, on this computer or elsewhere.
type Describer interface {
	ScorePhoto(ctx context.Context, req ScoreRequest) (*VLMScore, error)
	RankPhotos(ctx context.Context, req RankRequest) (*RankingResult, error)
	ProviderModelInfo() ModelInfo
}

var (
	_ Describer = (*Manager)(nil)
	_ Describer = (*Remote)(nil)
)
