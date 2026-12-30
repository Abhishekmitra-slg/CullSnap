//go:build windows

package scoring

import (
	"context"
	"fmt"
	"image"
)

const (
	yunetModelName   = "yunet_2023mar"
	yunetModelURL    = "" // not downloaded on Windows
	yunetModelSHA256 = "" // not downloaded on Windows
	yunetModelFile   = "face_detection_yunet_2023mar.onnx"
	yunetModelSize   = 232_589
)

// FaceDetectorPlugin is a stub on Windows where onnxruntime-purego is not supported.
// ONNX Runtime uses dlopen (Unix) which has no Windows equivalent in purego.
// Windows users can use the CloudProvider instead.
type FaceDetectorPlugin struct {
	modelManager *ModelManager
}

// Name returns the plugin identifier.
func (p *FaceDetectorPlugin) Name() string { return "face-detector" }

// Category returns CategoryDetection.
func (p *FaceDetectorPlugin) Category() PluginCategory { return CategoryDetection }

// Models returns the YuNet model spec (for UI display purposes).
func (p *FaceDetectorPlugin) Models() []ModelSpec {
	return []ModelSpec{
		{
			Name:     yunetModelName,
			Filename: yunetModelFile,
			URL:      yunetModelURL,
			SHA256:   yunetModelSHA256,
			Size:     yunetModelSize,
		},
	}
}

// Available always returns false on Windows.
func (p *FaceDetectorPlugin) Available() bool { return false }

// Init always returns an error on Windows.
func (p *FaceDetectorPlugin) Init(_ string) error {
	return fmt.Errorf("face-detector: ONNX runtime not supported on Windows (use cloud provider)")
}

// Close is a no-op on Windows.
func (p *FaceDetectorPlugin) Close() error { return nil }

// Process always returns an error on Windows.
func (p *FaceDetectorPlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{}, fmt.Errorf("face-detector: local ONNX not available on Windows")
}
