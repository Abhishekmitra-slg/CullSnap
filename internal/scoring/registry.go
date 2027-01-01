package scoring

import (
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// PluginStatus reports the current state of a registered plugin.
type PluginStatus struct {
	Name      string      `json:"name"`
	Category  string      `json:"category"`
	Available bool        `json:"available"`
	Models    []ModelSpec `json:"models"`
}

// Registry holds registered ScoringPlugin instances keyed by name.
type Registry struct {
	mu      sync.RWMutex
	plugins map[string]ScoringPlugin
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{
		plugins: make(map[string]ScoringPlugin),
	}
}

// Register stores p in the registry under its name, replacing any existing
// plugin with the same name.
func (r *Registry) Register(p ScoringPlugin) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.plugins[p.Name()] = p
	logger.Log.Debug("scoring: registry: registered plugin",
		"name", p.Name(),
		"category", p.Category().String(),
	)
}

// Get returns the plugin registered under name, or nil if not found.
func (r *Registry) Get(name string) ScoringPlugin {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.plugins[name]
}

// GetByCategory returns all plugins whose Category matches cat.
func (r *Registry) GetByCategory(cat PluginCategory) []ScoringPlugin {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var out []ScoringPlugin
	for _, p := range r.plugins {
		if p.Category() == cat {
			out = append(out, p)
		}
	}
	return out
}

// AllModels aggregates the ModelSpec lists from every registered plugin.
func (r *Registry) AllModels() []ModelSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var models []ModelSpec
	for _, p := range r.plugins {
		models = append(models, p.Models()...)
	}
	return models
}

// availableModels returns the names of the models of all available plugins, sorted.
func (r *Registry) availableModels() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var names []string
	for _, p := range r.plugins {
		if !p.Available() {
			continue
		}
		for _, spec := range p.Models() {
			names = append(names, spec.Name)
		}
	}
	slices.Sort(names)
	return names
}

// DownloadableModels returns the models that can be installed. It leaves out
// models without a download URL: face recognition has none yet, and waiting for
// its file would make every setup look failed.
func (r *Registry) DownloadableModels() []ModelSpec {
	var models []ModelSpec
	for _, spec := range r.AllModels() {
		if spec.URL == "" {
			logger.Log.Debug("scoring: registry: model has no download yet", "name", spec.Name)
			continue
		}
		models = append(models, spec)
	}
	return models
}

// Available reports true when at least one Detection plugin AND at least one
// Quality plugin are both Available.
func (r *Registry) Available() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var detOK, qualOK bool
	for _, p := range r.plugins {
		if !p.Available() {
			continue
		}
		switch p.Category() {
		case CategoryDetection:
			detOK = true
		case CategoryQuality:
			qualOK = true
		}
	}
	return detOK && qualOK
}

// InitAll calls Init(libPath) on every registered plugin, also after one failed.
// It returns the errors of Detection and Quality plugins. Those of Recognition and
// Expression plugins are only logged, because photos can be scored without them.
func (r *Registry) InitAll(libPath string) error {
	// Checking that the models load takes memory that is not needed until an analysis.
	defer returnFreedMemory()

	r.mu.RLock()
	plugins := make([]ScoringPlugin, 0, len(r.plugins))
	for _, p := range r.plugins {
		plugins = append(plugins, p)
	}
	r.mu.RUnlock()

	var errs []error
	for _, p := range plugins {
		if err := p.Init(libPath); err != nil {
			cat := p.Category()
			if cat == CategoryRecognition || cat == CategoryExpression {
				logger.Log.Warn("scoring: registry: optional plugin init failed, skipping",
					"name", p.Name(),
					"error", err.Error(),
				)
				continue
			}
			errs = append(errs, fmt.Errorf("scoring: registry: plugin %q (category=%s) init failed: %w",
				p.Name(), cat.String(), err))
			continue
		}
		logger.Log.Debug("scoring: registry: plugin initialised", "name", p.Name())
	}
	return errors.Join(errs...)
}

// Unload frees the memory of all models until they are used again. Call it when all
// photos are scored. Plugins that are still in use free theirs afterwards.
func (r *Registry) Unload() {
	r.mu.RLock()
	for _, p := range r.plugins {
		if u, ok := p.(interface{ Unload() }); ok {
			u.Unload()
		}
	}
	r.mu.RUnlock()
	returnFreedMemory()
	logger.Log.Debug("scoring: registry: models unloaded")
}

// CloseAll calls Close on every registered plugin and logs any errors.
func (r *Registry) CloseAll() {
	r.mu.RLock()
	plugins := make([]ScoringPlugin, 0, len(r.plugins))
	for _, p := range r.plugins {
		plugins = append(plugins, p)
	}
	r.mu.RUnlock()

	for _, p := range plugins {
		if err := p.Close(); err != nil {
			logger.Log.Info("scoring: registry: plugin close error",
				"name", p.Name(),
				"error", err.Error(),
			)
		} else {
			logger.Log.Debug("scoring: registry: plugin closed", "name", p.Name())
		}
	}
}

// PluginStatuses returns a snapshot of the status of every registered plugin.
func (r *Registry) PluginStatuses() []PluginStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	statuses := make([]PluginStatus, 0, len(r.plugins))
	for _, p := range r.plugins {
		statuses = append(statuses, PluginStatus{
			Name:      p.Name(),
			Category:  p.Category().String(),
			Available: p.Available(),
			Models:    p.Models(),
		})
	}
	return statuses
}
