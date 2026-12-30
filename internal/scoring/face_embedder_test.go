//go:build !windows

package scoring

import (
	"image"
	"image/color"
	"math"
	"testing"

	"golang.org/x/image/draw"
)

// TestFaceEmbedderPlugin_Interface verifies FaceEmbedderPlugin implements RecognitionPlugin.
func TestFaceEmbedderPlugin_Interface(t *testing.T) {
	var _ RecognitionPlugin = (*FaceEmbedderPlugin)(nil)
}

// TestFaceEmbedderPlugin_Metadata verifies name, category, and models count.
func TestFaceEmbedderPlugin_Metadata(t *testing.T) {
	p := &FaceEmbedderPlugin{}

	if got := p.Name(); got != "face-embedder" {
		t.Errorf("Name() = %q, want %q", got, "face-embedder")
	}

	if got := p.Category(); got != CategoryRecognition {
		t.Errorf("Category() = %v, want CategoryRecognition", got)
	}

	models := p.Models()
	if len(models) != 1 {
		t.Fatalf("Models() returned %d models, want 1", len(models))
	}
	if models[0].Name != aurafaceModelName {
		t.Errorf("Models()[0].Name = %q, want %q", models[0].Name, aurafaceModelName)
	}
	if models[0].Filename != aurafaceModelFile {
		t.Errorf("Models()[0].Filename = %q, want %q", models[0].Filename, aurafaceModelFile)
	}
}

// TestL2Normalize verifies that [3, 4] is normalized to [0.6, 0.8].
func TestL2Normalize(t *testing.T) {
	v := []float32{3, 4}
	got := l2Normalize(v)

	wantX := float32(0.6)
	wantY := float32(0.8)

	if math.Abs(float64(got[0]-wantX)) > 1e-6 {
		t.Errorf("l2Normalize[0] = %f, want %f", got[0], wantX)
	}
	if math.Abs(float64(got[1]-wantY)) > 1e-6 {
		t.Errorf("l2Normalize[1] = %f, want %f", got[1], wantY)
	}
}

// TestL2Normalize_ZeroVector verifies that a zero vector is returned unchanged.
func TestL2Normalize_ZeroVector(t *testing.T) {
	v := []float32{0, 0, 0}
	got := l2Normalize(v)

	for i, x := range got {
		if x != 0 {
			t.Errorf("l2Normalize zero vector[%d] = %f, want 0", i, x)
		}
	}
}

// TestAlignFace verifies that a tilted face ends up straight, with its points on
// the template the recognition model was trained with.
func TestAlignFace(t *testing.T) {
	colors := [5]color.RGBA{
		{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}, {R: 255, G: 255, A: 255}, {G: 255, B: 255, A: 255},
	}
	tests := []struct {
		name  string
		scale float64
		angle float64
	}{
		{"straight", 1, 0},
		{"large and tilted", 3, 0.4},
		{"upside down", 2, math.Pi},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := image.NewRGBA(image.Rect(-50, -50, 750, 750))
			face := FaceRegion{BoundingBox: image.Rect(100, 100, 600, 600)}
			sin, cos := math.Sincos(tt.angle)
			for i, p := range faceTemplate {
				dx, dy := (p[0]-56)*tt.scale, (p[1]-56)*tt.scale
				x, y := 350+dx*cos-dy*sin, 350+dx*sin+dy*cos
				radius := int(4 * tt.scale)
				spot := image.Rect(int(x)-radius, int(y)-radius, int(x)+radius, int(y)+radius)
				draw.Draw(img, spot, image.NewUniform(colors[i]), image.Point{}, draw.Src)
				face.Landmarks[i] = [2]float32{float32((x - 100) / 500), float32((y - 100) / 500)}
			}

			crop, ok := alignFace(img, face)
			if !ok {
				t.Fatal("alignFace rejected valid landmarks")
			}
			if crop.Bounds() != image.Rect(0, 0, faceCropSize, faceCropSize) {
				t.Fatalf("crop bounds = %v", crop.Bounds())
			}
			for i, p := range faceTemplate {
				if got := crop.RGBAAt(int(p[0]), int(p[1])); got != colors[i] {
					t.Errorf("point %d = %v, want %v", i, got, colors[i])
				}
			}
		})
	}
}

func TestAlignFace_NoLandmarks(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if _, ok := alignFace(img, FaceRegion{BoundingBox: image.Rect(10, 10, 50, 50)}); ok {
		t.Error("alignFace accepted a face without landmarks")
	}
}

func TestFaceTensor(t *testing.T) {
	crop := image.NewRGBA(image.Rect(0, 0, faceCropSize, faceCropSize))
	draw.Draw(crop, crop.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 0, B: 51, A: 255}), image.Point{}, draw.Src)
	tensor := faceTensor(crop)
	const plane = faceCropSize * faceCropSize
	if len(tensor) != 3*plane {
		t.Fatalf("tensor has %d values, want %d", len(tensor), 3*plane)
	}
	for channel, want := range []float64{1, -1, -0.6} { // RGB
		if got := float64(tensor[channel*plane+plane-1]); math.Abs(got-want) > 1e-6 {
			t.Errorf("channel %d = %v, want %v", channel, got, want)
		}
	}
}
