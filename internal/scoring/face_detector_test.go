//go:build !windows

package scoring

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"golang.org/x/image/draw"
)

// TestFaceDetectorPlugin_Interface verifies FaceDetectorPlugin implements ScoringPlugin.
func TestFaceDetectorPlugin_Interface(t *testing.T) {
	var _ ScoringPlugin = (*FaceDetectorPlugin)(nil)
}

// TestFaceDetectorPlugin_Metadata verifies name, category, and models count.
func TestFaceDetectorPlugin_Metadata(t *testing.T) {
	p := &FaceDetectorPlugin{}

	if got := p.Name(); got != "face-detector" {
		t.Errorf("Name() = %q, want %q", got, "face-detector")
	}

	if got := p.Category(); got != CategoryDetection {
		t.Errorf("Category() = %v, want CategoryDetection", got)
	}

	models := p.Models()
	if len(models) != 1 {
		t.Fatalf("Models() returned %d models, want 1", len(models))
	}
	if models[0].Name != yunetModelName {
		t.Errorf("Models()[0].Name = %q, want %q", models[0].Name, yunetModelName)
	}
	if models[0].Filename != yunetModelFile {
		t.Errorf("Models()[0].Filename = %q, want %q", models[0].Filename, yunetModelFile)
	}
}

// TestFaceDetectorPlugin_NotAvailableWithoutInit verifies Available() is false
// when the plugin has not been initialized.
func TestFaceDetectorPlugin_NotAvailableWithoutInit(t *testing.T) {
	tmp := t.TempDir()
	mm, err := NewModelManager(tmp)
	if err != nil {
		t.Fatalf("NewModelManager: %v", err)
	}
	p := &FaceDetectorPlugin{modelManager: mm}
	if p.Available() {
		t.Error("Available() = true, want false when not initialized")
	}
}

// TestIOU_NoOverlap checks that iou returns 0 for non-overlapping rectangles.
func TestIOU_NoOverlap(t *testing.T) {
	a := image.Rect(0, 0, 10, 10)
	b := image.Rect(20, 20, 30, 30)
	if got := iou(a, b); got != 0 {
		t.Errorf("iou(non-overlapping) = %f, want 0", got)
	}
}

// TestIOU_FullOverlap checks that iou returns 1 for identical rectangles.
func TestIOU_FullOverlap(t *testing.T) {
	a := image.Rect(0, 0, 10, 10)
	b := image.Rect(0, 0, 10, 10)
	if got := iou(a, b); got != 1.0 {
		t.Errorf("iou(identical) = %f, want 1.0", got)
	}
}

// TestIOU_PartialOverlap checks iou for a 5×5 intersection of two 10×10 boxes
// offset by 5 in both axes.
//
//	a = Rect(0,0,10,10)  area=100
//	b = Rect(5,5,15,15)  area=100
//	intersection = Rect(5,5,10,10)  area=25
//	union = 100+100-25 = 175
//	iou = 25/175 ≈ 0.1429
func TestIOU_PartialOverlap(t *testing.T) {
	a := image.Rect(0, 0, 10, 10)
	b := image.Rect(5, 5, 15, 15)

	want := 25.0 / 175.0
	got := iou(a, b)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("iou(partial) = %f, want %f", got, want)
	}
}

// TestNMS_RemovesDuplicates verifies that NMS removes a heavily overlapping box
// while keeping a non-overlapping one.
//
// Input: 3 faces — face0 and face1 overlap (iou > threshold), face2 does not.
// Expected: face0 (highest confidence) and face2 are kept; face1 is suppressed.
func TestNMS_RemovesDuplicates(t *testing.T) {
	faces := []FaceRegion{
		{BoundingBox: image.Rect(0, 0, 10, 10), Confidence: 0.9},   // face0
		{BoundingBox: image.Rect(1, 1, 11, 11), Confidence: 0.8},   // face1 — overlaps face0
		{BoundingBox: image.Rect(50, 50, 60, 60), Confidence: 0.7}, // face2 — separate
	}

	result := nms(faces, 0.4)
	if len(result) != 2 {
		t.Fatalf("nms returned %d faces, want 2", len(result))
	}
	// Highest confidence face should be first.
	if result[0].Confidence != 0.9 {
		t.Errorf("result[0].Confidence = %f, want 0.9", result[0].Confidence)
	}
}

// TestNMS_EmptyInput verifies that NMS handles an empty slice gracefully.
func TestNMS_EmptyInput(t *testing.T) {
	result := nms([]FaceRegion{}, 0.4)
	if len(result) != 0 {
		t.Errorf("nms(empty) returned %d faces, want 0", len(result))
	}
}

// yunetTensors returns model outputs in which no cell holds a face.
func yunetTensors() map[string][]float32 {
	tensors := make(map[string][]float32)
	for _, stride := range yunetStrides {
		cells := (yunetInputSize / stride) * (yunetInputSize / stride)
		tensors[fmt.Sprintf("cls_%d", stride)] = make([]float32, cells)
		tensors[fmt.Sprintf("obj_%d", stride)] = make([]float32, cells)
		tensors[fmt.Sprintf("bbox_%d", stride)] = make([]float32, cells*4)
		tensors[fmt.Sprintf("kps_%d", stride)] = make([]float32, cells*10)
	}
	return tensors
}

// TestDecodeYuNet_NoFaces guards against a repeat of an earlier bug, where
// photos without people were reported to hold thousands of faces.
func TestDecodeYuNet_NoFaces(t *testing.T) {
	tensors := yunetTensors()
	for _, stride := range yunetStrides {
		for _, name := range []string{"bbox", "kps"} {
			data := tensors[fmt.Sprintf("%s_%d", name, stride)]
			for i := range data {
				data[i] = 2 // large values that must not be taken for scores
			}
		}
	}
	faces, err := decodeYuNet(tensors, image.Rect(0, 0, 640, 480), 1, yunetConfThresh)
	if err != nil {
		t.Fatalf("decodeYuNet: %v", err)
	}
	if len(faces) != 0 {
		t.Fatalf("got %d faces, want none", len(faces))
	}
}

func TestDecodeYuNet_PlacesFace(t *testing.T) {
	// One face in the stride 32 grid at column 4, row 3, 64x64 input pixels.
	const cell = 3*20 + 4
	withFace := func(cls, obj float32) map[string][]float32 {
		tensors := yunetTensors()
		tensors["cls_32"][cell] = cls
		tensors["obj_32"][cell] = obj
		tensors["bbox_32"][cell*4+2] = float32(math.Log(2))
		tensors["bbox_32"][cell*4+3] = float32(math.Log(2))
		tensors["kps_32"][cell*10] = -0.5 // left eye, a quarter into the box
		return tensors
	}

	tests := []struct {
		name     string
		cls, obj float32
		bounds   image.Rectangle
		scale    float64
		want     image.Rectangle // empty: no face expected
		wantEyeX float32
	}{
		{"same size", 0.9, 0.9, image.Rect(0, 0, 640, 640), 1, image.Rect(96, 64, 160, 128), 0.25},
		{"photo half the size", 0.9, 0.9, image.Rect(0, 0, 320, 200), 2, image.Rect(48, 32, 80, 64), 0.25},
		{"photo with an offset", 0.9, 0.9, image.Rect(10, 20, 650, 660), 1, image.Rect(106, 84, 170, 148), 0.25},
		{"clipped to the photo", 0.9, 0.9, image.Rect(0, 0, 144, 640), 1, image.Rect(96, 64, 144, 128), 1.0 / 3},
		{"scores above one", 1.2, 1.1, image.Rect(0, 0, 640, 640), 1, image.Rect(96, 64, 160, 128), 0.25},
		{"one low score", 0.9, 0.3, image.Rect(0, 0, 640, 640), 1, image.Rectangle{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			faces, err := decodeYuNet(withFace(tt.cls, tt.obj), tt.bounds, tt.scale, yunetConfThresh)
			if err != nil {
				t.Fatalf("decodeYuNet: %v", err)
			}
			if tt.want.Empty() {
				if len(faces) != 0 {
					t.Fatalf("got %d faces, want none", len(faces))
				}
				return
			}
			if len(faces) != 1 {
				t.Fatalf("got %d faces, want 1", len(faces))
			}
			face := faces[0]
			if face.BoundingBox != tt.want {
				t.Errorf("box = %v, want %v", face.BoundingBox, tt.want)
			}
			if face.Confidence < yunetConfThresh || face.Confidence > 1 {
				t.Errorf("confidence = %v, want %v to 1", face.Confidence, yunetConfThresh)
			}
			if got := face.Landmarks[0][0]; math.Abs(float64(got-tt.wantEyeX)) > 1e-4 {
				t.Errorf("left eye x = %v, want %v", got, tt.wantEyeX)
			}
		})
	}
}

func TestDecodeYuNet_UnexpectedOutput(t *testing.T) {
	missing := yunetTensors()
	delete(missing, "kps_16")
	short := yunetTensors()
	short["cls_8"] = short["cls_8"][:10]

	for name, tensors := range map[string]map[string][]float32{
		"missing output": missing, "short output": short, "no outputs": nil,
	} {
		if _, err := decodeYuNet(tensors, image.Rect(0, 0, 640, 640), 1, yunetConfThresh); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
}

func TestPreprocessForYuNet(t *testing.T) {
	img := image.NewRGBA(image.Rect(5, 5, 305, 155)) // 300x150, not at the origin
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 200, G: 100, B: 50, A: 255}), image.Point{}, draw.Src)

	tensor, scale := preprocessForYuNet(img, yunetInputSize)
	plane := yunetInputSize * yunetInputSize
	if len(tensor) != 3*plane {
		t.Fatalf("tensor has %d values, want %d", len(tensor), 3*plane)
	}
	if want := 640.0 / 300; math.Abs(scale-want) > 1e-9 {
		t.Errorf("scale = %v, want %v", scale, want)
	}
	// Row 100 lies in the photo, row 400 in the black area below it.
	inside, below := 100*yunetInputSize+320, 400*yunetInputSize+320
	for channel, want := range []float32{50, 100, 200} { // BGR
		if got := tensor[channel*plane+inside]; math.Abs(float64(got-want)) > 1 {
			t.Errorf("channel %d in the photo = %v, want %v", channel, got, want)
		}
		if got := tensor[channel*plane+below]; got != 0 {
			t.Errorf("channel %d below the photo = %v, want 0", channel, got)
		}
	}
}
