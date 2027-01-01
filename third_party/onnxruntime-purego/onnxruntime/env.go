package onnxruntime

import (
	"fmt"

	"github.com/shota3506/onnxruntime-purego/onnxruntime/internal/api"
)

// Env represents an ONNX Runtime environment that manages global state
// and configuration for all inference sessions.
type Env struct {
	ptr     api.OrtEnv
	runtime *Runtime
}

// NewEnv creates a new ONNX Runtime environment with the specified logging level and identifier.
// The logLevel parameter controls logging verbosity, and logID is used to tag log messages.
func (r *Runtime) NewEnv(logID string, logLevel LoggingLevel) (*Env, error) {
	logIDBytes := append([]byte(logID), 0)
	var envPtr api.OrtEnv

	status := r.apiFuncs.CreateEnv(logLevel, &logIDBytes[0], &envPtr)
	if err := r.statusError(status); err != nil {
		return nil, fmt.Errorf("failed to create environment: %w", err)
	}

	// Official Windows builds record telemetry events unless told not to, and
	// CullSnap promises that none is collected. No environment is handed out
	// with telemetry on.
	if err := r.statusError(r.apiFuncs.DisableTelemetryEvents(envPtr)); err != nil {
		r.apiFuncs.ReleaseEnv(envPtr)
		return nil, fmt.Errorf("failed to turn off telemetry: %w", err)
	}

	return &Env{
		ptr:     envPtr,
		runtime: r,
	}, nil
}

// Close releases the environment and frees associated resources.
func (e *Env) Close() {
	if e.ptr != 0 && e.runtime != nil && e.runtime.apiFuncs != nil {
		e.runtime.apiFuncs.ReleaseEnv(e.ptr)
		e.ptr = 0
	}
}
