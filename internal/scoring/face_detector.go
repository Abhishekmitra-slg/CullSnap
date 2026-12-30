//go:build !windows

package scoring

import (
	"context"
	"cullsnap/internal/logger"
	"fmt"
	"image"
	"math"
	"sort"
	"sync"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
	"golang.org/x/image/draw"
)

const (
	yunetModelName = "yunet_2023mar"
	// yunetModelURL points at OpenCV's own copy of the model. It names an exact
	// revision, because a file that is replaced on "main" would no longer match
	// the hash. YuNet is MIT licensed. It replaced SCRFD, whose publisher allows
	// non-commercial research use only.
	// Input:  "input" — [1, 3, 640, 640] float32, BGR, 0-255
	// Outputs, for each stride 8/16/32:
	//   cls_N, obj_N — [1, cells, 1] class and face confidence
	//   bbox_N       — [1, cells, 4] center offset and log size
	//   kps_N        — [1, cells, 10] five landmarks (x, y)
	yunetModelURL    = "https://huggingface.co/opencv/face_detection_yunet/resolve/3cc26e7f1014a5ee5d74a42acee58bafc9d0a310/face_detection_yunet_2023mar.onnx"
	yunetModelSHA256 = "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4"
	yunetModelFile   = "face_detection_yunet_2023mar.onnx"
	yunetModelSize   = 232_589
	yunetInputSize   = 640
	yunetIOUThresh   = 0.3

	// yunetConfThresh was chosen on 300px thumbnails, the size the app analyses.
	// At 0.8, 13 of 1,000 photos without people get a face, the same as with the
	// previous model. At 0.6 it is 64.
	yunetConfThresh = 0.8
)

// yunetStrides are the cell sizes, in input pixels, of the three output grids.
var yunetStrides = [...]int{8, 16, 32}

// FaceDetectorPlugin is a ScoringPlugin that finds faces with OpenCV's
// YuNet model via ONNX.
type FaceDetectorPlugin struct {
	modelManager *ModelManager
	runtime      *onnxruntime.Runtime
	env          *onnxruntime.Env
	session      *onnxruntime.Session
	mu           sync.Mutex
	initialized  bool
}

// Name returns the plugin identifier.
func (p *FaceDetectorPlugin) Name() string { return "face-detector" }

// Category returns CategoryDetection.
func (p *FaceDetectorPlugin) Category() PluginCategory { return CategoryDetection }

// Models returns the single YuNet model spec required by this plugin.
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

// Available reports whether the model is loaded. A model that was downloaded but
// could not be loaded is not available, because every photo would fail.
func (p *FaceDetectorPlugin) Available() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.initialized && p.session != nil
}

// Init loads the ONNX runtime from libPath and registers the YuNet model.
// If the model is already downloaded, the session is loaded immediately.
func (p *FaceDetectorPlugin) Init(libPath string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.initialized {
		// The model may have been downloaded since the last Init.
		if p.session == nil && p.modelManager != nil && p.modelManager.IsDownloaded(yunetModelName) {
			return p.loadSessionLocked()
		}
		logger.Log.Debug("scoring: face-detector already initialized")
		return nil
	}

	logger.Log.Info("scoring: face-detector init", "libPath", libPath)

	rt, err := onnxruntime.NewRuntime(libPath, 23)
	if err != nil {
		return fmt.Errorf("face-detector: load ONNX runtime: %w", err)
	}

	env, err := rt.NewEnv("cullsnap-yunet", onnxruntime.LoggingLevelWarning)
	if err != nil {
		rt.Close() //nolint:errcheck,gosec // best effort
		return fmt.Errorf("face-detector: create ONNX environment: %w", err)
	}

	p.runtime = rt
	p.env = env
	p.initialized = true

	logger.Log.Info("scoring: face-detector ONNX runtime initialized")

	// Load session immediately if the model is already on disk.
	if p.modelManager != nil && p.modelManager.IsDownloaded(yunetModelName) {
		return p.loadSessionLocked()
	}

	return nil
}

// loadSessionLocked creates an ONNX inference session. Must be called with p.mu held.
func (p *FaceDetectorPlugin) loadSessionLocked() error {
	modelPath, err := p.modelManager.VerifiedPath(yunetModelName)
	if err != nil {
		return fmt.Errorf("face-detector: %w", err)
	}
	logger.Log.Info("scoring: face-detector loading YuNet model", "path", modelPath)

	sess, err := p.runtime.NewSession(p.env, modelPath, &onnxruntime.SessionOptions{
		IntraOpNumThreads: 2,
	})
	if err != nil {
		return fmt.Errorf("face-detector: create ONNX session: %w", err)
	}

	p.session = sess

	logger.Log.Info("scoring: face-detector YuNet model loaded",
		"inputs", sess.InputNames(),
		"outputs", sess.OutputNames(),
	)

	return nil
}

// Close releases ONNX runtime resources.
func (p *FaceDetectorPlugin) Close() error {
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

	logger.Log.Debug("scoring: face-detector ONNX runtime closed")
	return nil
}

// Process runs YuNet face detection on img and returns detected FaceRegions.
func (p *FaceDetectorPlugin) Process(ctx context.Context, img image.Image) (PluginResult, error) {
	p.mu.Lock()
	if !p.initialized || p.session == nil {
		p.mu.Unlock()
		return PluginResult{}, fmt.Errorf("face-detector: not initialized or model not loaded")
	}
	session := p.session
	rt := p.runtime
	p.mu.Unlock()

	bounds := img.Bounds()
	if bounds.Empty() {
		return PluginResult{}, fmt.Errorf("face-detector: image is empty")
	}
	logger.Log.Debug("scoring: face-detector processing image",
		"width", bounds.Dx(),
		"height", bounds.Dy(),
	)

	inputData, scale := preprocessForYuNet(img, yunetInputSize)

	inputTensor, err := onnxruntime.NewTensorValue(rt, inputData, []int64{1, 3, yunetInputSize, yunetInputSize})
	if err != nil {
		return PluginResult{}, fmt.Errorf("face-detector: create input tensor: %w", err)
	}
	defer inputTensor.Close()

	inputName := "input"
	if names := session.InputNames(); len(names) > 0 {
		inputName = names[0]
	}

	outputs, err := session.Run(ctx, map[string]*onnxruntime.Value{
		inputName: inputTensor,
	})
	if err != nil {
		return PluginResult{}, fmt.Errorf("face-detector: ONNX inference: %w", err)
	}
	defer func() {
		for _, v := range outputs {
			v.Close()
		}
	}()

	tensors := make(map[string][]float32, len(outputs))
	for name, val := range outputs {
		data, _, err := onnxruntime.GetTensorData[float32](val)
		if err != nil {
			return PluginResult{}, fmt.Errorf("face-detector: read output %s: %w", name, err)
		}
		tensors[name] = data
	}

	faces, err := decodeYuNet(tensors, bounds, scale, yunetConfThresh)
	if err != nil {
		return PluginResult{}, fmt.Errorf("face-detector: %w", err)
	}
	faces = nms(faces, yunetIOUThresh)

	logger.Log.Debug("scoring: face-detector detection complete",
		"faceCount", len(faces),
	)

	return PluginResult{Faces: faces}, nil
}

// preprocessForYuNet fits img into a size×size square and returns it as a flat
// NCHW tensor in BGR order with values from 0 to 255, plus the scale it used.
// The photo keeps its proportions, because stretched faces are harder to find.
// The unused part of the square stays black.
func preprocessForYuNet(img image.Image, size int) (tensor []float32, scale float64) {
	bounds := img.Bounds()
	scale = float64(size) / float64(max(bounds.Dx(), bounds.Dy()))
	w := min(size, max(1, int(math.Round(float64(bounds.Dx())*scale))))
	h := min(size, max(1, int(math.Round(float64(bounds.Dy())*scale))))

	canvas := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.BiLinear.Scale(canvas, image.Rect(0, 0, w, h), img, bounds, draw.Src, nil)

	plane := size * size
	tensor = make([]float32, 3*plane)
	for i := range plane {
		tensor[i] = float32(canvas.Pix[i*4+2])
		tensor[plane+i] = float32(canvas.Pix[i*4+1])
		tensor[2*plane+i] = float32(canvas.Pix[i*4])
	}
	return tensor, scale
}

// decodeYuNet turns the raw YuNet outputs into faces in the coordinates of the
// photo. It follows FaceDetectorYN in OpenCV. A missing or short output is an
// error: treating it as "no faces" would silently lower the photo's score.
func decodeYuNet(tensors map[string][]float32, bounds image.Rectangle, scale float64, confThresh float32) ([]FaceRegion, error) {
	var faces []FaceRegion
	for _, stride := range yunetStrides {
		cols := yunetInputSize / stride
		cells := cols * cols

		cls := tensors[fmt.Sprintf("cls_%d", stride)]
		obj := tensors[fmt.Sprintf("obj_%d", stride)]
		box := tensors[fmt.Sprintf("bbox_%d", stride)]
		kps := tensors[fmt.Sprintf("kps_%d", stride)]
		if len(cls) != cells || len(obj) != cells || len(box) != cells*4 || len(kps) != cells*10 {
			return nil, fmt.Errorf("unexpected model output for stride %d: cls %d, obj %d, bbox %d, kps %d values",
				stride, len(cls), len(obj), len(box), len(kps))
		}

		for i := range cells {
			conf := math.Sqrt(clamp01(float64(cls[i])) * clamp01(float64(obj[i])))
			if conf < float64(confThresh) {
				continue
			}
			col, row := float64(i%cols), float64(i/cols)
			// toPhoto converts model input pixels to photo pixels.
			toPhoto := float64(stride) / scale

			cx := (col + float64(box[i*4])) * toPhoto
			cy := (row + float64(box[i*4+1])) * toPhoto
			w := math.Exp(float64(box[i*4+2])) * toPhoto
			h := math.Exp(float64(box[i*4+3])) * toPhoto

			// Clip to the photo: later steps crop the face out of it.
			rect := image.Rect(
				int(math.Round(cx-w/2)), int(math.Round(cy-h/2)),
				int(math.Round(cx+w/2)), int(math.Round(cy+h/2)),
			).Add(bounds.Min).Intersect(bounds)
			if rect.Empty() {
				continue
			}

			face := FaceRegion{BoundingBox: rect, Confidence: conf}
			for k := range face.Landmarks {
				x := (col+float64(kps[i*10+k*2]))*toPhoto + float64(bounds.Min.X)
				y := (row+float64(kps[i*10+k*2+1]))*toPhoto + float64(bounds.Min.Y)
				// Normalised to the face box.
				face.Landmarks[k] = [2]float32{
					float32((x - float64(rect.Min.X)) / float64(rect.Dx())),
					float32((y - float64(rect.Min.Y)) / float64(rect.Dy())),
				}
			}
			faces = append(faces, face)
		}
	}
	return faces, nil
}

// nms applies non-maximum suppression to faces, keeping the highest-confidence
// detection and removing overlapping detections above iouThresh.
func nms(faces []FaceRegion, iouThresh float64) []FaceRegion {
	if len(faces) == 0 {
		return faces
	}

	// Sort descending by confidence.
	sort.Slice(faces, func(i, j int) bool {
		return faces[i].Confidence > faces[j].Confidence
	})

	suppressed := make([]bool, len(faces))
	result := make([]FaceRegion, 0, len(faces))

	for i := range faces {
		if suppressed[i] {
			continue
		}
		result = append(result, faces[i])
		// Suppress all lower-confidence detections that overlap significantly.
		for j := i + 1; j < len(faces); j++ {
			if suppressed[j] {
				continue
			}
			if iou(faces[i].BoundingBox, faces[j].BoundingBox) > iouThresh {
				suppressed[j] = true
			}
		}
	}

	return result
}

// iou computes the intersection-over-union of two rectangles.
func iou(a, b image.Rectangle) float64 {
	inter := a.Intersect(b)
	interArea := float64(inter.Dx() * inter.Dy())
	if interArea <= 0 {
		return 0
	}

	aArea := float64(a.Dx() * a.Dy())
	bArea := float64(b.Dx() * b.Dy())
	union := aArea + bArea - interArea
	if union <= 0 {
		return 0
	}

	return interArea / union
}
