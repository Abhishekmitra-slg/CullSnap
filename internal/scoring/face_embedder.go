//go:build !windows

package scoring

import (
	"context"
	"cullsnap/internal/logger"
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

const (
	aurafaceModelName = "auraface_v1"
	// aurafaceModelURL names an exact revision, because a file that is replaced
	// on "main" would no longer match the hash. AuraFace is Apache-2.0 licensed.
	// The better known InsightFace models allow non-commercial research only.
	// Input:  [1, 3, 112, 112] float32, RGB, -1 to 1, with the face lined up
	// Output: [1, 512]
	aurafaceModelURL    = "https://huggingface.co/fal/AuraFace-v1/resolve/af6d057c9b0ec4071d4c49c80e3539258798b609/glintr100.onnx"
	aurafaceModelSHA256 = "a7933ea5330113b01c9b60351d8f4c33003f145d8470ac5f0e52ee2effe25c60"
	aurafaceModelFile   = "auraface_v1_glintr100.onnx"
	aurafaceModelSize   = 260_694_151
	faceCropSize        = 112
	faceEmbedDim        = 512

	// minFaceHeight is the smallest face, in pixels, that is compared with others.
	// Below it, different people start to look alike to the model.
	minFaceHeight = 40
)

// faceTemplate holds where the eyes, nose and mouth corners belong in the
// 112x112 input. Recognition models are trained on faces lined up like this, and
// lose much of their accuracy on plain crops.
var faceTemplate = [5][2]float64{
	{38.2946, 51.6963}, {73.5318, 51.5014}, {56.0252, 71.7366}, {41.5493, 92.3655}, {70.7299, 92.2041},
}

// FaceEmbedderPlugin is a ScoringPlugin and RecognitionPlugin that runs AuraFace
// via ONNX to produce 512-dimensional L2-normalized face embeddings.
// It implements the RecognitionPlugin interface: use ProcessRegions for embedding;
// Process returns an error directing callers to use ProcessRegions instead.
type FaceEmbedderPlugin struct {
	modelManager *ModelManager
	runtime      *onnxruntime.Runtime
	env          *onnxruntime.Env
	session      *onnxruntime.Session
	mu           sync.Mutex
	initialized  bool
}

// Name returns the plugin identifier.
func (p *FaceEmbedderPlugin) Name() string { return "face-embedder" }

// Category returns CategoryRecognition.
func (p *FaceEmbedderPlugin) Category() PluginCategory { return CategoryRecognition }

// Models returns the single AuraFace model spec required by this plugin.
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

// Available reports whether the model is loaded. A model that was downloaded but
// could not be loaded is not available, because every photo would fail.
func (p *FaceEmbedderPlugin) Available() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.initialized && p.session != nil
}

// Init loads the ONNX runtime from libPath and registers the AuraFace model.
// If the model is already downloaded, the session is loaded immediately.
func (p *FaceEmbedderPlugin) Init(libPath string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.initialized {
		// The model may have been downloaded since the last Init.
		if p.session == nil && p.modelManager != nil && p.modelManager.IsDownloaded(aurafaceModelName) {
			return p.loadSessionLocked()
		}
		logger.Log.Debug("scoring: face-embedder already initialized")
		return nil
	}

	logger.Log.Info("scoring: face-embedder init", "libPath", libPath)

	rt, err := onnxruntime.NewRuntime(libPath, 23)
	if err != nil {
		return fmt.Errorf("face-embedder: load ONNX runtime: %w", err)
	}

	env, err := rt.NewEnv("cullsnap-auraface", onnxruntime.LoggingLevelWarning)
	if err != nil {
		rt.Close() //nolint:errcheck,gosec // best effort
		return fmt.Errorf("face-embedder: create ONNX environment: %w", err)
	}

	p.runtime = rt
	p.env = env
	p.initialized = true

	logger.Log.Info("scoring: face-embedder ONNX runtime initialized")

	// Load session immediately if the model is already on disk.
	if p.modelManager != nil && p.modelManager.IsDownloaded(aurafaceModelName) {
		return p.loadSessionLocked()
	}

	return nil
}

// loadSessionLocked creates an ONNX inference session. Must be called with p.mu held.
func (p *FaceEmbedderPlugin) loadSessionLocked() error {
	modelPath, err := p.modelManager.VerifiedPath(aurafaceModelName)
	if err != nil {
		return fmt.Errorf("face-embedder: %w", err)
	}
	logger.Log.Info("scoring: face-embedder loading AuraFace model", "path", modelPath)

	sess, err := p.runtime.NewSession(p.env, modelPath, &onnxruntime.SessionOptions{
		IntraOpNumThreads: 2,
	})
	if err != nil {
		return fmt.Errorf("face-embedder: create ONNX session: %w", err)
	}

	p.session = sess

	logger.Log.Info("scoring: face-embedder AuraFace model loaded",
		"inputs", sess.InputNames(),
		"outputs", sess.OutputNames(),
	)

	return nil
}

// Close releases ONNX runtime resources.
func (p *FaceEmbedderPlugin) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.session != nil {
		p.session.Close()
		p.session = nil
	}
	if p.env != nil {
		p.env.Close()
		p.env = nil
	}
	if p.runtime != nil {
		p.runtime.Close() //nolint:errcheck,gosec // best effort cleanup
		p.runtime = nil
	}
	p.initialized = false

	logger.Log.Debug("scoring: face-embedder ONNX runtime closed")
	return nil
}

// Process always returns an error directing the caller to use ProcessRegions.
// AuraFace operates on pre-cropped face regions, not full images.
func (p *FaceEmbedderPlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{}, fmt.Errorf("face-embedder: use ProcessRegions to embed detected faces")
}

// ProcessRegions iterates over each detected face in faces, crops and aligns it
// from img, runs AuraFace inference, and returns L2-normalized 512-dimensional
// embeddings in PluginResult.Embeddings. Faces that are too small or have no usable
// landmarks are left out. Any other face without an embedding is an error, because
// the caller could not tell it from a face that cannot be recognised.
func (p *FaceEmbedderPlugin) ProcessRegions(ctx context.Context, img image.Image, faces []FaceRegion) (PluginResult, error) {
	p.mu.Lock()
	if !p.initialized || p.session == nil {
		p.mu.Unlock()
		return PluginResult{}, fmt.Errorf("face-embedder: not initialized or model not loaded")
	}
	session := p.session
	rt := p.runtime
	p.mu.Unlock()

	logger.Log.Debug("scoring: face-embedder processing regions",
		"faceCount", len(faces),
	)

	embeddings := make([]FaceEmbedding, 0, len(faces))

	for i, face := range faces {
		// Check for context cancellation between faces.
		select {
		case <-ctx.Done():
			return PluginResult{}, ctx.Err()
		default:
		}

		if face.BoundingBox.Dy() < minFaceHeight {
			logger.Log.Debug("scoring: face-embedder skipping small face", "faceIdx", i, "height", face.BoundingBox.Dy())
			continue
		}
		crop, ok := alignFace(img, face)
		if !ok {
			logger.Log.Debug("scoring: face-embedder skipping face without usable landmarks", "faceIdx", i)
			continue
		}
		inputData := faceTensor(crop)

		inputTensor, err := onnxruntime.NewTensorValue(rt, inputData, []int64{1, 3, faceCropSize, faceCropSize})
		if err != nil {
			return PluginResult{}, fmt.Errorf("face-embedder: create input tensor for face %d: %w", i, err)
		}

		inputName := "input"
		if names := session.InputNames(); len(names) > 0 {
			inputName = names[0]
		}

		outputs, err := session.Run(ctx, map[string]*onnxruntime.Value{
			inputName: inputTensor,
		})
		inputTensor.Close()
		if err != nil {
			return PluginResult{}, fmt.Errorf("face-embedder: ONNX inference for face %d: %w", i, err)
		}

		var embedding []float32
		for _, v := range outputs {
			data, _, err := onnxruntime.GetTensorData[float32](v)
			v.Close()
			if err != nil {
				logger.Log.Warn("scoring: face-embedder get tensor data failed", "faceIdx", i, "error", err)
				continue
			}
			if len(data) == faceEmbedDim {
				embedding = l2Normalize(data)
				break
			}
			// Accept any output with sufficient elements and take first faceEmbedDim.
			if len(data) >= faceEmbedDim {
				embedding = l2Normalize(data[:faceEmbedDim])
				break
			}
		}

		if embedding == nil {
			return PluginResult{}, fmt.Errorf("face-embedder: no valid embedding for face %d", i)
		}

		embeddings = append(embeddings, FaceEmbedding{
			DetectionID: int64(i),
			Embedding:   embedding,
		})

		logger.Log.Debug("scoring: face-embedder embedded face",
			"faceIdx", i,
			"embedDim", len(embedding),
		)
	}

	logger.Log.Debug("scoring: face-embedder complete",
		"inputFaces", len(faces),
		"embeddedFaces", len(embeddings),
	)

	return PluginResult{Embeddings: embeddings}, nil
}

// alignFace turns, scales and moves the face so that its eyes, nose and mouth
// land on faceTemplate. It returns false when the landmarks cannot be used.
func alignFace(img image.Image, face FaceRegion) (*image.RGBA, bool) {
	bb := face.BoundingBox
	var src [5][2]float64
	var srcMean, dstMean [2]float64
	for i, lm := range face.Landmarks {
		src[i][0] = float64(bb.Min.X) + float64(lm[0])*float64(bb.Dx())
		src[i][1] = float64(bb.Min.Y) + float64(lm[1])*float64(bb.Dy())
		for axis := range 2 {
			srcMean[axis] += src[i][axis] / 5
			dstMean[axis] += faceTemplate[i][axis] / 5
		}
	}

	// Least-squares fit of a rotation with uniform scale: [a -b; b a].
	var a, b, spread float64
	for i := range src {
		px, py := src[i][0]-srcMean[0], src[i][1]-srcMean[1]
		qx, qy := faceTemplate[i][0]-dstMean[0], faceTemplate[i][1]-dstMean[1]
		a += px*qx + py*qy
		b += px*qy - py*qx
		spread += px*px + py*py
	}
	if spread < 1e-6 || a*a+b*b < 1e-12 {
		return nil, false
	}
	a /= spread
	b /= spread

	out := image.NewRGBA(image.Rect(0, 0, faceCropSize, faceCropSize))
	draw.BiLinear.Transform(out, f64.Aff3{
		a, -b, dstMean[0] - a*srcMean[0] + b*srcMean[1],
		b, a, dstMean[1] - b*srcMean[0] - a*srcMean[1],
	}, img, img.Bounds(), draw.Src, nil)
	return out, true
}

// faceTensor returns a lined up face as a flat NCHW tensor in RGB order with
// values from -1 to 1.
func faceTensor(crop *image.RGBA) []float32 {
	const plane = faceCropSize * faceCropSize
	tensor := make([]float32, 3*plane)
	for i := range plane {
		for channel := range 3 {
			tensor[channel*plane+i] = float32(crop.Pix[i*4+channel])/127.5 - 1
		}
	}
	return tensor
}

// l2Normalize returns a unit-length copy of v. If the L2 norm is zero, v is
// returned unchanged to avoid division by zero.
func l2Normalize(v []float32) []float32 {
	var sumSq float64
	for _, x := range v {
		sumSq += float64(x) * float64(x)
	}

	norm := math.Sqrt(sumSq)
	if norm == 0 {
		out := make([]float32, len(v))
		copy(out, v)
		return out
	}

	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / norm)
	}
	return out
}
