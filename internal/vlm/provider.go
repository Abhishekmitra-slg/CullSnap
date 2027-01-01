package vlm

import (
	"context"
	"cullsnap/internal/describe"
)

// HardwareTier classifies the host machine's capability for VLM inference.
type HardwareTier int

const (
	TierLegacy  HardwareTier = iota // CPU-only, <8GB RAM — VLM disabled
	TierBasic                       // 8-12GB RAM — E2B only
	TierCapable                     // 16GB+ RAM, Apple M-series or discrete GPU — E4B
	TierPower                       // 32GB+, M-series Pro/Max/Ultra — E4B full precision
)

// String returns a human-readable name for the hardware tier.
func (t HardwareTier) String() string {
	switch t {
	case TierLegacy:
		return "legacy"
	case TierBasic:
		return "basic"
	case TierCapable:
		return "capable"
	case TierPower:
		return "power"
	default:
		return "unknown"
	}
}

// VLMProvider is the interface every VLM backend must implement.
type VLMProvider interface {
	Name() string
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Health(ctx context.Context) error
	ScorePhoto(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error)
	RankPhotos(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error)
	ModelInfo() describe.ModelInfo
}

// HardwareProfile describes the host machine's hardware.
type HardwareProfile struct {
	CPUCores   int
	CPUModel   string
	TotalRAMMB int64
	AvailRAMMB int64
	GPUName    string
	GPUType    GPUType
	VRAMMB     int64
	OS         string
	Arch       string
	Tier       HardwareTier
	MLXCapable bool
}

// GPUType classifies the GPU type.
type GPUType int

const (
	GPUNone GPUType = iota
	GPUAppleSilicon
	GPUNVIDIA
	GPUAMD
	GPUIntegrated
)

// TokenBudgetPolicy controls token spending per session.
type TokenBudgetPolicy struct {
	Mode          string // "local" (unlimited) or "cloud" (budgeted)
	MaxPerPhoto   int
	MaxPerBatch   int
	MaxPerSession int // 0 = unlimited
	SessionUsed   int
}
