package scoring

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
)

// EyeStatePlugin scores how closed the eyes of each detected face are. It only
// informs: the score does not take part in a photo's overall score or ranking,
// because laughing and looking down read as closed and are often worth keeping.
type EyeStatePlugin struct {
	modelManager *ModelManager
	mesh, blink  onnxModel
}

// Name returns the plugin identifier.
func (p *EyeStatePlugin) Name() string { return "eye-state" }

// Category returns CategoryExpression.
func (p *EyeStatePlugin) Category() PluginCategory { return CategoryExpression }

// Models returns the mesh and blendshape models.
func (p *EyeStatePlugin) Models() []ModelSpec { return eyeModels() }

// Available reports whether both models can be used.
func (p *EyeStatePlugin) Available() bool { return p.mesh.available() && p.blink.available() }

// Init writes the models out of the app, loads the ONNX runtime from libPath and
// checks that the models load.
func (p *EyeStatePlugin) Init(libPath string) error {
	if err := installEyeModels(p.modelManager); err != nil {
		return fmt.Errorf("eye-state: %w", err)
	}
	if err := errors.Join(
		p.mesh.init(libPath, p.modelManager, meshModelName),
		p.blink.init(libPath, p.modelManager, blinkModelName),
	); err != nil {
		return fmt.Errorf("eye-state: %w", err)
	}
	return nil
}

// Unload frees the memory of the models until they are used again.
func (p *EyeStatePlugin) Unload() {
	p.mesh.unload()
	p.blink.unload()
}

// Close releases ONNX runtime resources.
func (p *EyeStatePlugin) Close() error {
	if err := errors.Join(p.mesh.close(), p.blink.close()); err != nil {
		return fmt.Errorf("eye-state: %w", err)
	}
	return nil
}

// Process is not used: the eyes are judged face by face, with ProcessRegions.
func (p *EyeStatePlugin) Process(_ context.Context, _ image.Image) (PluginResult, error) {
	return PluginResult{}, fmt.Errorf("eye-state: use ProcessRegions")
}

// ProcessRegions returns one blink score for each face, from 0 (open) to 1 (closed),
// or EyesNotJudged.
func (p *EyeStatePlugin) ProcessRegions(ctx context.Context, img image.Image, faces []FaceRegion) (PluginResult, error) {
	meshRT, mesh, err := p.mesh.acquire(p.modelManager, meshModelName)
	if err != nil {
		return PluginResult{}, fmt.Errorf("eye-state: %w", err)
	}
	defer p.mesh.release()
	blinkRT, blink, err := p.blink.acquire(p.modelManager, blinkModelName)
	if err != nil {
		return PluginResult{}, fmt.Errorf("eye-state: %w", err)
	}
	defer p.blink.release()

	scores := make([]float64, len(faces))
	for i, face := range faces {
		if err := ctx.Err(); err != nil {
			return PluginResult{}, err
		}
		scores[i] = EyesNotJudged
		square, ok := squareForFace(face)
		if !ok {
			continue
		}
		// A second reading, placed by the first, agrees much better with MediaPipe.
		var points []point
		for range 2 {
			if points, ok, err = readMesh(ctx, meshRT, mesh, img, square); err != nil {
				return PluginResult{}, fmt.Errorf("eye-state: face %d: %w", i, err)
			}
			if !ok {
				break
			}
			square = squareForMesh(points)
		}
		if !ok {
			continue
		}
		if scores[i], err = readBlink(ctx, blinkRT, blink, points); err != nil {
			return PluginResult{}, fmt.Errorf("eye-state: face %d: %w", i, err)
		}
		logger.Log.Debug("scoring: eye-state", "face", i, "blink", scores[i])
	}
	return PluginResult{EyeBlink: scores}, nil
}

// runModel feeds one input to session and returns the named outputs.
func runModel(ctx context.Context, rt *onnxruntime.Runtime, session *onnxruntime.Session,
	input string, data []float32, shape []int64, outputs ...string,
) ([][]float32, error) {
	tensor, err := onnxruntime.NewTensorValue(rt, data, shape)
	if err != nil {
		return nil, fmt.Errorf("create input tensor: %w", err)
	}
	defer tensor.Close()
	values, err := session.Run(ctx, map[string]*onnxruntime.Value{input: tensor})
	if err != nil {
		return nil, fmt.Errorf("run model: %w", err)
	}
	defer func() {
		for _, v := range values {
			v.Close()
		}
	}()
	found := make([][]float32, len(outputs))
	for i, name := range outputs {
		v, ok := values[name]
		if !ok {
			return nil, fmt.Errorf("model has no output %q", name)
		}
		out, _, err := onnxruntime.GetTensorData[float32](v)
		if err != nil {
			return nil, fmt.Errorf("read output %q: %w", name, err)
		}
		found[i] = append([]float32(nil), out...)
	}
	return found, nil
}

// readMesh returns the mesh points of the face in square, in picture coordinates.
// ok is false if the model sees no face there.
func readMesh(ctx context.Context, rt *onnxruntime.Runtime, session *onnxruntime.Session, img image.Image, square faceSquare) (points []point, ok bool, err error) {
	out, err := runModel(ctx, rt, session, "image", square.crop(img),
		[]int64{1, meshInput, meshInput, 3}, "landmarks", "presence_logit")
	if err != nil {
		return nil, false, err
	}
	landmarks, presence := out[0], out[1]
	if len(landmarks) != meshPoints*3 || len(presence) != 1 {
		return nil, false, fmt.Errorf("mesh model returned %d and %d values", len(landmarks), len(presence))
	}
	// A logit of 0 is a probability of one half.
	if presence[0] < 0 {
		return nil, false, nil
	}
	points = make([]point, meshPoints)
	for i := range points {
		points[i] = square.toPicture(float64(landmarks[i*3]), float64(landmarks[i*3+1]))
	}
	return points, true, nil
}

// readBlink returns how closed the eyes are. The lower of the two eyes counts, so
// that a wink does not read as closed eyes.
func readBlink(ctx context.Context, rt *onnxruntime.Runtime, session *onnxruntime.Session, points []point) (float64, error) {
	const eyeBlinkLeft, eyeBlinkRight, blendshapes = 9, 10, 52
	input := make([]float32, 0, len(blendshapePoints)*2)
	for _, i := range &blendshapePoints {
		input = append(input, float32(points[i].x), float32(points[i].y))
	}
	out, err := runModel(ctx, rt, session, "points", input,
		[]int64{1, int64(len(blendshapePoints)), 2}, "blendshapes")
	if err != nil {
		return 0, err
	}
	if len(out[0]) != blendshapes {
		return 0, fmt.Errorf("blendshape model returned %d values", len(out[0]))
	}
	return math.Max(0, math.Min(1, float64(min(out[0][eyeBlinkLeft], out[0][eyeBlinkRight])))), nil
}
