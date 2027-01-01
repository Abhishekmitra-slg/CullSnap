package scoring

import (
	"crypto/sha256"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

// The models of the eye check are Google's MediaPipe Face Mesh V2 and Blendshape V2
// (Apache-2.0). Google publishes them as TFLite only, so tools/eyemodels/convert.py
// converts its file to ONNX. The result is small enough to be part of the app,
// which then depends on nobody's server for it.
const (
	meshModelName   = "facemesh_v2"
	meshModelSHA256 = "797001ac39bb178daf1354292ad5d7a3b69d00f1550641d50f424dcc600775ab"
	meshModelFile   = "face_mesh_v2.onnx"
	meshModelSize   = 2_837_899

	blinkModelName   = "blendshapes_v2"
	blinkModelSHA256 = "30660f668e48486cb02d924f7ff6791d31815b86c0cf307f2079b0a123d46427"
	blinkModelFile   = "face_blendshapes_v2.onnx"
	blinkModelSize   = 1_087_011
)

// The licence travels with the files, as Apache-2.0 asks.
//
//go:embed eyemodels
var eyeModelFiles embed.FS

// eyeModels describes the models of the eye check. They have no URL: they are
// written out of the app by installEyeModels.
func eyeModels() []ModelSpec {
	return []ModelSpec{
		{Name: meshModelName, Filename: meshModelFile, SHA256: meshModelSHA256, Size: meshModelSize},
		{Name: blinkModelName, Filename: blinkModelFile, SHA256: blinkModelSHA256, Size: blinkModelSize},
	}
}

// installEyeModels puts the models and their licence into the model folder, where
// ONNX Runtime reads them from. A file that is already right is left alone.
func installEyeModels(m *ModelManager) error {
	files := map[string]string{
		"LICENSE": "face_eye_models_LICENSE.txt",
		"NOTICE":  "face_eye_models_NOTICE.txt",
	}
	for _, spec := range eyeModels() {
		files[spec.Filename] = spec.Filename
	}
	for source, target := range files {
		data, err := eyeModelFiles.ReadFile("eyemodels/" + source)
		if err != nil {
			return fmt.Errorf("failed to read %s from the app: %w", source, err)
		}
		if err := writeIfChanged(filepath.Join(m.modelsDir, target), data); err != nil {
			return fmt.Errorf("failed to install %s: %w", target, err)
		}
	}
	return nil
}

// writeIfChanged replaces the file at path by data, unless it holds that already.
// The file appears complete or not at all.
func writeIfChanged(path string, data []byte) error {
	if provision.Verify(path, fmt.Sprintf("%x", sha256.Sum256(data))) == nil {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return fmt.Errorf("failed to create a temporary file: %w", err)
	}
	defer func() {
		_ = tmp.Close()           // already closed after success
		_ = os.Remove(tmp.Name()) // already renamed after success
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("failed to write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write: %w", err)
	}
	if err := os.Chmod(tmp.Name(), modelFilePerm); err != nil {
		return fmt.Errorf("failed to set permissions: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("failed to move into place: %w", err)
	}
	logger.Log.Debug("scoring: installed file from the app", "path", path)
	return nil
}
