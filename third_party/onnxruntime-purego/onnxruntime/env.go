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

	// Official Windows builds record telemetry events unless told not to, and
	// CullSnap collects none. This comes before CreateEnv, which records the
	// first one. ONNX Runtime keeps the switch for the whole process and ignores
	// the environment passed here (checked in the source of 1.23).
	if err := r.statusError(r.apiFuncs.DisableTelemetryEvents(0)); err != nil {
		return nil, fmt.Errorf("failed to turn off telemetry: %w", err)
	}

	status := r.apiFuncs.CreateEnv(logLevel, &logIDBytes[0], &envPtr)
	if err := r.statusError(status); err != nil {
		return nil, fmt.Errorf("failed to create environment: %w", err)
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
