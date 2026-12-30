//go:build !windows

package scoring

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
)

// onnxModel is one ONNX model with the runtime it needs. The runtime stays loaded,
// but the model is only in memory while photos are analyzed: the face recognition
// model alone takes hundreds of megabytes, which most sessions never use.
type onnxModel struct {
	mu      sync.Mutex
	runtime *onnxruntime.Runtime
	env     *onnxruntime.Env
	session *onnxruntime.Session // nil while the model is not in memory
	// usable is set once the model file was loaded successfully. A file that was
	// downloaded but cannot be loaded would fail on every photo.
	usable bool
	users  int // calls that use session right now
	// loadErr is why the model could not be loaded again. It lasts until unload, so
	// that the other photos fail at once instead of each trying the file again.
	loadErr error
	// unloadWhenIdle asks the last user to unload the model, because freeing it
	// under a running call would crash the app.
	unloadWhenIdle bool
}

// available reports whether the model can be used.
func (m *onnxModel) available() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usable
}

// init loads the runtime, and checks that the model can be loaded if its file is there.
// Calling it again is safe, and picks up a model that was downloaded since.
func (m *onnxModel) init(libPath string, models *ModelManager, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.runtime == nil {
		logger.Log.Info("scoring: loading ONNX runtime", "model", name, "libPath", libPath)
		rt, err := onnxruntime.NewRuntime(libPath, 23)
		if err != nil {
			return fmt.Errorf("load ONNX runtime: %w", err)
		}
		env, err := rt.NewEnv("cullsnap-"+name, onnxruntime.LoggingLevelWarning)
		if err != nil {
			rt.Close() //nolint:errcheck,gosec // best effort
			return fmt.Errorf("create ONNX environment: %w", err)
		}
		m.runtime, m.env = rt, env
	}

	if m.usable || models == nil || !models.IsDownloaded(name) {
		return nil
	}
	if err := m.loadLocked(models, name); err != nil {
		return err
	}
	m.usable = true
	m.unloadLocked()
	return nil
}

// acquire returns the model, and loads it first if it is not in memory. The caller
// must call release when it no longer uses the model.
func (m *onnxModel) acquire(models *ModelManager, name string) (*onnxruntime.Runtime, *onnxruntime.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.usable {
		return nil, nil, errors.New("not initialized or model not loaded")
	}
	if m.loadErr != nil {
		return nil, nil, m.loadErr
	}
	if m.session == nil {
		if err := m.loadLocked(models, name); err != nil {
			m.loadErr = err
			return nil, nil, err
		}
	}
	m.users++
	m.unloadWhenIdle = false // new work needs the model again
	return m.runtime, m.session, nil
}

// release ends the use that acquire started.
func (m *onnxModel) release() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.users--
	if m.unloadWhenIdle {
		m.unloadLocked()
	}
}

// unload frees the memory of the model, once no call uses it. The model stays
// available, and the next acquire loads it again.
func (m *onnxModel) unload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unloadLocked()
}

// close frees the model and the runtime.
func (m *onnxModel) close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.users > 0 {
		return errors.New("model is in use")
	}
	m.unloadLocked()
	if m.env != nil {
		m.env.Close()
		m.env = nil
	}
	if m.runtime != nil {
		m.runtime.Close() //nolint:errcheck,gosec // best effort cleanup
		m.runtime = nil
	}
	m.usable = false
	return nil
}

// loadLocked reads the model into memory. Must be called with m.mu held.
func (m *onnxModel) loadLocked(models *ModelManager, name string) error {
	start := time.Now()
	path, err := models.VerifiedPath(name)
	if err != nil {
		return err
	}
	session, err := m.runtime.NewSession(m.env, path, &onnxruntime.SessionOptions{
		IntraOpNumThreads: 2,
	})
	if err != nil {
		return fmt.Errorf("create ONNX session: %w", err)
	}
	m.session = session
	logger.Log.Info("scoring: model loaded", "model", name, "took", time.Since(start),
		"inputs", session.InputNames(), "outputs", session.OutputNames())
	return nil
}

// unloadLocked frees the model, or leaves that to its last user. Must be called with
// m.mu held.
func (m *onnxModel) unloadLocked() {
	if m.users > 0 {
		m.unloadWhenIdle = true
		return
	}
	m.unloadWhenIdle = false
	if errors.Is(m.loadErr, provision.ErrChecksumMismatch) || errors.Is(m.loadErr, fs.ErrNotExist) {
		// Only a new download helps, and the app asks for one when a model is not
		// available. Not done in acquire, because photos would then be analyzed
		// without this model instead of keeping their earlier result.
		m.usable = false
		logger.Log.Warn("scoring: model is no longer usable", "error", m.loadErr)
	}
	m.loadErr = nil
	if m.session == nil {
		return
	}
	m.session.Close()
	m.session = nil
	logger.Log.Debug("scoring: model unloaded")
}
