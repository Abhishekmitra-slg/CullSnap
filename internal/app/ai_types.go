package app

import (
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
)

// AIScoringStatus contains the current state of AI scoring.
type AIScoringStatus struct {
	Enabled   bool                   `json:"enabled"`
	Plugins   []scoring.PluginStatus `json:"plugins"`
	Ready     bool                   `json:"ready"`
	HasModels bool                   `json:"hasModels"`
	// MissingBytes is the size of the models that a download would still fetch.
	MissingBytes int64 `json:"missingBytes"`
}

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

// VLMStatus reports the VLM engine state to the frontend.
type VLMStatus struct {
	State        string `json:"state"`
	ModelName    string `json:"modelName"`
	Backend      string `json:"backend"`
	Uptime       string `json:"uptime"`
	Available    bool   `json:"available"`
	HardwareTier string `json:"hardwareTier"`
	SetupIssue   string `json:"setupIssue"` // why a chosen model cannot be used, or empty
}

// vlmStatusFromManager converts a vlm.ManagerStatus + hardware probe into a VLMStatus.
func vlmStatusFromManager(s vlm.ManagerStatus, tier vlm.HardwareTier) VLMStatus {
	return VLMStatus{
		State:        s.State,
		ModelName:    s.ModelName,
		Backend:      s.Backend,
		Uptime:       s.Uptime,
		Available:    tier != vlm.TierLegacy && vlm.EngineSupported(),
		HardwareTier: tier.String(),
	}
}

// VLMDetailedStatus extends VLMStatus with runtime stats for the engine status panel.
type VLMDetailedStatus struct {
	VLMStatus
	RestartCount int   `json:"restartCount"`
	InferCount   int   `json:"inferCount"`
	RAMUsageMB   int64 `json:"ramUsageMB"`
}

// AIStorageInfo reports disk usage for AI-related data.
type AIStorageInfo struct {
	ModelSizeMB    int64  `json:"modelSizeMB"`
	RuntimeSizeMB  int64  `json:"runtimeSizeMB"`
	ScoresDBSizeMB int64  `json:"scoresDBSizeMB"`
	TotalMB        int64  `json:"totalMB"`
	ModelName      string `json:"modelName"`
	RuntimeName    string `json:"runtimeName"`
	// PaidDescriptions is how many descriptions came from an AI provider.
	PaidDescriptions int `json:"paidDescriptions"`
}

// VLMStaleStatus reports whether VLM scores for a folder are outdated.
type VLMStaleStatus struct {
	Stale         bool     `json:"stale"`
	StaleFolders  []string `json:"staleFolders"`
	CurrentPrompt int      `json:"currentPrompt"`
}
