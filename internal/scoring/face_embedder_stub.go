//go:build windows

package scoring

import (
	"context"
	"fmt"
	"image"
)

const (
	aurafaceModelName   = "auraface_v1"
	aurafaceModelURL    = "" // not downloaded on Windows
	aurafaceModelSHA256 = "" // not downloaded on Windows
	aurafaceModelFile   = "auraface_v1_glintr100.onnx"
	aurafaceModelSize   = 260_694_151
)

// FaceEmbedderPlugin is a stub on Windows where onnxruntime-purego is not supported.
// ONNX Runtime uses dlopen (Unix) which has no Windows equivalent in purego.
// Windows users can use the CloudProvider instead.
type FaceEmbedderPlugin struct {
	modelManager *ModelManager
}

// Name returns the plugin identifier.
func (p *FaceEmbedderPlugin) Name() string { return "face-embedder" }

// Category returns CategoryRecognition.
func (p *FaceEmbedderPlugin) Category() PluginCategory { return CategoryRecognition }

// Models returns the AuraFace model spec (for UI display purposes).
func (p *FaceEmbedderPlugin) Models() []ModelSpec {
	return []ModelSpec{
		{
			Name:     aurafaceModelName,
			Filename: aurafaceModelFile,
			URL:      aurafaceModelURL,
			SHA256:   aurafaceModelSHA256,
			Size:     aurafaceModelSize,
		},
	}
}

// Available always returns false on Windows.
func (p *FaceEmbedderPlugin) Available() bool { return false }

// Init always returns an error on Windows.
func (p *FaceEmbedderPlugin) Init(_ string) error {
	return fmt.Errorf("face-embedder: ONNX runtime not supported on Windows (use cloud provider)")
}

// Close is a no-op on Windows.
func (p *FaceEmbedderPlugin) Close() error { return nil }

// Process always returns an error on Windows.
func (p *FaceEmbedderPlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{}, fmt.Errorf("face-embedder: local ONNX not available on Windows")
}

// ProcessRegions always returns an error on Windows.
func (p *FaceEmbedderPlugin) ProcessRegions(_ context.Context, _ image.Image, _ []FaceRegion) (PluginResult, error) {
	return PluginResult{}, fmt.Errorf("face-embedder: local ONNX not available on Windows")
}
