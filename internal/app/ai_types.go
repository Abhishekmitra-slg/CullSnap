package app

import "cullsnap/internal/scoring"

// AIScoringStatus contains the current state of AI scoring.
type AIScoringStatus struct {
	Enabled   bool                   `json:"enabled"`
	Plugins   []scoring.PluginStatus `json:"plugins"`
	Ready     bool                   `json:"ready"`
	HasModels bool                   `json:"hasModels"`
	// MissingBytes is the size of the models that a download would still fetch.
	MissingBytes int64 `json:"missingBytes"`
}

// AIStepEvent is emitted during AI analysis to report progress on a step.
type AIStepEvent struct {
	Step      string `json:"step"`
	Current   int    `json:"current"`
	Total     int    `json:"total"`
	PhotoPath string `json:"photoPath,omitempty"`
}

// AICompleteEvent is emitted when AI analysis finishes successfully.
type AICompleteEvent struct {
	Scored    int     `json:"scored"`
	Faces     int     `json:"faces"`
	Clusters  int     `json:"clusters"`
	ElapsedMs int64   `json:"elapsedMs"`
	TopPhoto  string  `json:"topPhoto"`
	TopScore  float64 `json:"topScore"`
	Cancelled bool    `json:"cancelled"`
	// Described is the number of photos that got a description in this run.
	Described int `json:"described"`
	// Undescribed photos have no description yet, and the next analysis tries them.
	Undescribed int `json:"undescribed"`
	// Undescribable photos failed too often to be tried again.
	Undescribable int `json:"undescribable"`
	// Paid is set for a run that sent photos to a provider.
	Paid *AIPaidResult `json:"paid,omitempty"`
}

// AIPaidResult is what one start or continuation of a paid run used.
type AIPaidResult struct {
	Priced      bool    `json:"priced"` // false: tokens count, not dollars
	SpentUSD    float64 `json:"spentUSD"`
	SpentTokens int64   `json:"spentTokens"`
	Limit       string  `json:"limit"` // "run" or "month" if it stopped there, else ""
	Left        int     `json:"left"`  // photos of the run still without a description
}

// AIWeightsConfig exposes score weights to the frontend for the Settings UI.
type AIWeightsConfig struct {
	Aesthetic   float64 `json:"aesthetic"`
	Sharpness   float64 `json:"sharpness"`
	Face        float64 `json:"face"`
	Composition float64 `json:"composition"`
}

// VLMPhotoResult is emitted per-photo during VLM Stage 4.
type VLMPhotoResult struct {
	PhotoPath   string  `json:"photoPath"`
	Aesthetic   float64 `json:"aesthetic"`
	Composition float64 `json:"composition"`
	SceneType   string  `json:"sceneType"`
	Explanation string  `json:"explanation"`
}
