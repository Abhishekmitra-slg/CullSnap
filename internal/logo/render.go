package logo

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// The colours of the dark theme in frontend/src/styles/tokens.css.
var (
	bladeColor  = color.RGBA{0xf2, 0xf2, 0xf2, 0xff}
	pickedColor = color.RGBA{0x3e, 0xcf, 0x7a, 0xff}
	tileTop     = color.RGBA{0x38, 0x38, 0x38, 0xff}
	tileBottom  = color.RGBA{0x17, 0x17, 0x17, 0xff}
	rimTop      = color.RGBA{0x5c, 0x5c, 0x5c, 0xff}
	rimBottom   = color.RGBA{0x2e, 0x2e, 0x2e, 0xff}
)

// The largest icons, in pixels, that get the small and the tiny drawing.
const (
	smallUpTo = 32
	tinyUpTo  = 20
)

// Icon draws the logo on a tile that fills the whole picture, as Windows and
// Linux show it.
func Icon(size int) *image.RGBA {
	return onTile(size, float64(size))
}

// MacIcon draws the logo as Apple's template wants it: with an empty margin, in
// which the shadow lies. Without the margin it would look larger than the other
// icons of the Dock.
func MacIcon(size int) *image.RGBA {
	const body = 824.0 / 1024
	s := float64(size)
	shadow := blurred(mask(size, tile(s*body).placed(1, point{s / 2, s/2 + s*0.012})), int(s*0.01))
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.DrawMask(img, img.Rect, image.NewUniform(color.RGBA{A: 0x66}), image.Point{}, shadow, image.Point{}, draw.Over)
	draw.Draw(img, img.Rect, onTile(size, s*body), image.Point{}, draw.Over)
	return img
}

func onTile(size int, body float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	centre := point{float64(size) / 2, float64(size) / 2}
	top, bottom := centre.y-body/2, centre.y+body/2

	s := regular
	switch {
	case size <= tinyUpTo:
		s = tiny
	case size <= smallUpTo:
		s = small
	}
	// The rim keeps the tile's edge visible on a dark taskbar.
	rim := math.Max(body*0.006, 0.5)
	fill(img, tile(body).placed(1, centre), gradient{top, bottom, rimTop, rimBottom})
	fill(img, tile(body-2*rim).placed(1, centre), gradient{top, bottom, tileTop, tileBottom})

	m := s.mark()
	for _, blade := range m.rest {
		fill(img, blade.placed(body, centre), image.NewUniform(bladeColor))
	}
	fill(img, m.picked.placed(body, centre), image.NewUniform(pickedColor))
	return img
}

func fill(img *image.RGBA, o outline, c image.Image) {
	draw.DrawMask(img, img.Rect, c, image.Point{}, mask(img.Rect.Dx(), o), image.Point{}, draw.Over)
}

// mask returns how much of each pixel the shape covers.
func mask(size int, o outline) *image.Alpha {
	z := vector.NewRasterizer(size, size)
	z.MoveTo(float32(o.start.x), float32(o.start.y))
	for _, s := range o.segments {
		if s.curve {
			z.CubeTo(float32(s.c1.x), float32(s.c1.y), float32(s.c2.x), float32(s.c2.y), float32(s.to.x), float32(s.to.y))
		} else {
			z.LineTo(float32(s.to.x), float32(s.to.y))
		}
	}
	z.ClosePath()
	m := image.NewAlpha(image.Rect(0, 0, size, size))
	z.Draw(m, m.Rect, image.Opaque, image.Point{})
	return m
}

// blurred softens a mask. Three box blurs come close to a real shadow.
func blurred(m *image.Alpha, radius int) *image.Alpha {
	for range 3 {
		m = boxBlurTurned(boxBlurTurned(m, radius), radius)
	}
	return m
}

// boxBlurTurned blurs each row of a square mask and swaps rows and columns, so
// that a second call blurs the other direction and turns the mask back.
func boxBlurTurned(m *image.Alpha, radius int) *image.Alpha {
	size := m.Rect.Dx()
	turned := image.NewAlpha(m.Rect)
	width := 2*radius + 1
	for y := range size {
		row := m.Pix[y*m.Stride : y*m.Stride+size]
		sum := 0
		for x := -radius; x < size; x++ {
			if x+radius < size {
				sum += int(row[x+radius])
			}
			if x-radius-1 >= 0 {
				sum -= int(row[x-radius-1])
			}
			if x >= 0 {
				turned.Pix[x*turned.Stride+y] = uint8(sum / width)
			}
		}
	}
	return turned
}

// gradient is an endless picture that goes from one colour to another downwards.
type gradient struct {
	top, bottom float64
	from, to    color.RGBA
}

// ColorModel implements image.Image.
func (g gradient) ColorModel() color.Model { return color.RGBAModel }

// Bounds implements image.Image.
func (g gradient) Bounds() image.Rectangle { return image.Rect(-1e9, -1e9, 1e9, 1e9) }

// At implements image.Image.
func (g gradient) At(_, y int) color.Color {
	t := min(max((float64(y)+0.5-g.top)/(g.bottom-g.top), 0), 1)
	mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-t) + float64(b)*t)) }
	return color.RGBA{mix(g.from.R, g.to.R), mix(g.from.G, g.to.G), mix(g.from.B, g.to.B), 0xff}
}
