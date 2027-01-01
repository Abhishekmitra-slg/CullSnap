package scoring

import (
	"image"
	"math"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// The eye check runs MediaPipe's face mesh on a square around a face and then its
// blendshape model on some of the mesh points. These are the parts of that which
// need no model.

const (
	meshInput  = 256 // side of the square the mesh model reads
	meshPoints = 478
	// meshMargin is how much larger than the face the square is. 1.4 agreed best
	// with MediaPipe's own pipeline when both were run on the same faces.
	meshMargin = 1.4
	// minEyeFace is the smallest face, in pixels, whose eyes are judged. The check
	// was measured on faces of about this size and up.
	minEyeFace = 64
	// maxEyeTurn is how far the nose may be beside the middle of the eyes, as a part
	// of the distance between them, before a face counts as turned away.
	maxEyeTurn = 0.35
	// EyesNotJudged is the blink score of a face whose eyes were not judged: too
	// small, turned away, or not found by the mesh.
	EyesNotJudged = -1.0
)

type point struct{ x, y float64 }

// faceSquare is a square of the picture, turned by angle so that the eyes are level.
type faceSquare struct {
	centre      point
	side, angle float64
}

// squareForFace returns the square to read a detected face from. ok is false if the
// eyes of this face cannot be judged.
func squareForFace(face FaceRegion) (square faceSquare, ok bool) {
	box := face.BoundingBox
	if min(box.Dx(), box.Dy()) < minEyeFace {
		return faceSquare{}, false
	}
	mark := func(i int) point {
		return point{
			float64(box.Min.X) + float64(face.Landmarks[i][0])*float64(box.Dx()),
			float64(box.Min.Y) + float64(face.Landmarks[i][1])*float64(box.Dy()),
		}
	}
	right, left, nose := mark(0), mark(1), mark(2)
	dx, dy := left.x-right.x, left.y-right.y
	apart := dx*dx + dy*dy
	if apart < 1 {
		return faceSquare{}, false
	}
	// Where the nose is along the line through the eyes: 0 is between them.
	turn := ((nose.x-(left.x+right.x)/2)*dx + (nose.y-(left.y+right.y)/2)*dy) / apart
	if math.Abs(turn) > maxEyeTurn {
		return faceSquare{}, false
	}
	return faceSquare{
		centre: point{float64(box.Min.X+box.Max.X) / 2, float64(box.Min.Y+box.Max.Y) / 2},
		side:   meshMargin * float64(max(box.Dx(), box.Dy())),
		angle:  math.Atan2(dy, dx),
	}, true
}

// squareForMesh returns the square for a second reading, from the points of a first
// one, which place the face more exactly than the detector's box does.
func squareForMesh(points []point) faceSquare {
	low, high := points[0], points[0]
	for _, p := range points {
		low = point{min(low.x, p.x), min(low.y, p.y)}
		high = point{max(high.x, p.x), max(high.y, p.y)}
	}
	// 33 and 263 are the outer corners of the two eyes.
	a, b := points[33], points[263]
	return faceSquare{
		centre: point{(low.x + high.x) / 2, (low.y + high.y) / 2},
		side:   meshMargin * max(high.x-low.x, high.y-low.y),
		angle:  math.Atan2(b.y-a.y, b.x-a.x),
	}
}

// crop returns the square as the mesh model reads it: rows of RGB values from 0 to 1.
// What lies outside the picture is black.
func (s faceSquare) crop(img image.Image) []float32 {
	k := meshInput / s.side
	cos, sin := math.Cos(s.angle), math.Sin(s.angle)
	const half = meshInput / 2
	out := image.NewRGBA(image.Rect(0, 0, meshInput, meshInput))
	draw.BiLinear.Transform(out, f64.Aff3{
		k * cos, k * sin, half - k*(cos*s.centre.x+sin*s.centre.y),
		-k * sin, k * cos, half - k*(-sin*s.centre.x+cos*s.centre.y),
	}, img, img.Bounds(), draw.Src, nil)
	tensor := make([]float32, meshInput*meshInput*3)
	for i := range meshInput * meshInput {
		for c := range 3 {
			tensor[i*3+c] = float32(out.Pix[i*4+c]) / 255
		}
	}
	return tensor
}

// toPicture places a point of the square back in the picture.
func (s faceSquare) toPicture(x, y float64) point {
	k := meshInput / s.side
	cos, sin := math.Cos(s.angle), math.Sin(s.angle)
	const half = meshInput / 2
	dx, dy := (x-half)/k, (y-half)/k
	return point{s.centre.x + cos*dx - sin*dy, s.centre.y + sin*dx + cos*dy}
}

// blendshapePoints are the mesh points the blendshape model reads, in its order
// (kLandmarksSubsetIdxs of MediaPipe's face_blendshapes_graph.cc).
var blendshapePoints = [146]int{
	0, 1, 4, 5, 6, 7, 8, 10, 13, 14, 17, 21, 33, 37, 39,
	40, 46, 52, 53, 54, 55, 58, 61, 63, 65, 66, 67, 70, 78, 80,
	81, 82, 84, 87, 88, 91, 93, 95, 103, 105, 107, 109, 127, 132, 133,
	136, 144, 145, 146, 148, 149, 150, 152, 153, 154, 155, 157, 158, 159, 160,
	161, 162, 163, 168, 172, 173, 176, 178, 181, 185, 191, 195, 197, 234, 246,
	249, 251, 263, 267, 269, 270, 276, 282, 283, 284, 285, 288, 291, 293, 295,
	296, 297, 300, 308, 310, 311, 312, 314, 317, 318, 321, 323, 324, 332, 334,
	336, 338, 356, 361, 362, 365, 373, 374, 375, 377, 378, 379, 380, 381, 382,
	384, 385, 386, 387, 388, 389, 390, 397, 398, 400, 402, 405, 409, 415, 454,
	466, 468, 469, 470, 471, 472, 473, 474, 475, 476, 477,
}
