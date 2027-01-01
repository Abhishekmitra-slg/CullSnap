package logo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"strings"
)

// windowsSizes are the sizes that Windows picks from at the usual screen scales.
var windowsSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// faviconSizes are those of a browser tab and a bookmark.
var faviconSizes = []int{16, 32, 48}

// Files returns every file made from the logo, by its path in the repository.
func Files() (map[string][]byte, error) {
	files := map[string][]byte{
		"frontend/src/ui/Logo/shapes.ts": shapesModule(),
	}
	for path, img := range map[string]image.Image{
		// Wails makes the Mac's .icns file from it, and the README shows it.
		"build/appicon.png": MacIcon(1024),
		// The window icon on Linux.
		"internal/assets/icon.png": Icon(256),
	} {
		data, err := encodePNG(img)
		if err != nil {
			return nil, fmt.Errorf("failed to encode %s: %w", path, err)
		}
		files[path] = data
	}
	for path, sizes := range map[string][]int{
		"build/windows/icon.ico": windowsSizes,
		"docs/favicon.ico":       faviconSizes,
	} {
		ico, err := icoFile(sizes)
		if err != nil {
			return nil, fmt.Errorf("failed to make %s: %w", path, err)
		}
		files[path] = ico
	}
	return files, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// shapesModule returns the mark for the app's own pages, where the theme gives
// the colours.
func shapesModule() []byte {
	const size = 100
	m := regular.mark()
	// Without a tile, the mark fills its box.
	scale := size / (2 * (regular.radius + regular.step/2))
	centre := point{size / 2, size / 2}
	rest := make([]string, len(m.rest))
	for i, blade := range m.rest {
		rest[i] = blade.placed(scale, centre).svg()
	}
	return fmt.Appendf(nil, `// Written by tools/logo. Change internal/logo and run it again instead of editing.

/** The blades of the shutter, in a box of %d by %d. */
export const BLADES = '%s';

/** The picked blade, in the same box. */
export const PICKED = '%s';
`, size, size, strings.Join(rest, ""), m.picked.placed(scale, centre).svg())
}

// icoFile returns an .ico file. All but the largest picture are bitmaps,
// because some Windows programs can't read a small PNG inside an .ico file.
func icoFile(sizes []int) ([]byte, error) {
	const headerSize, entrySize = 6, 16
	var directory, pictures bytes.Buffer
	put := func(b *bytes.Buffer, values ...any) error {
		for _, v := range values {
			if err := binary.Write(b, binary.LittleEndian, v); err != nil {
				return err
			}
		}
		return nil
	}
	if err := put(&directory, uint16(0), uint16(1), uint16(len(sizes))); err != nil {
		return nil, err
	}
	for _, size := range sizes {
		data := bitmap(Icon(size))
		if size == 256 {
			var err error
			if data, err = encodePNG(Icon(size)); err != nil {
				return nil, err
			}
		}
		offset := headerSize + entrySize*len(sizes) + pictures.Len()
		// A width of 256 is written as 0, which is what uint8 makes of it.
		err := put(&directory, uint8(size), uint8(size), uint16(0), uint16(1), uint16(32), uint32(len(data)), uint32(offset))
		if err != nil {
			return nil, err
		}
		pictures.Write(data)
	}
	return append(directory.Bytes(), pictures.Bytes()...), nil
}

// bitmap returns a picture in the format inside .ico files: a header that counts
// the height twice, the rows from the bottom up, and an unused one-bit mask.
func bitmap(img *image.RGBA) []byte {
	size := img.Rect.Dx()
	maskStride := (size + 31) / 32 * 4
	var b []byte
	le := binary.LittleEndian
	b = le.AppendUint32(b, 40)
	b = le.AppendUint32(b, uint32(size))
	b = le.AppendUint32(b, uint32(2*size))
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 32)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, uint32(size*size*4+maskStride*size))
	b = append(b, make([]byte, 16)...)
	for y := size - 1; y >= 0; y-- {
		for x := range size {
			c := img.RGBAAt(x, y)
			// The file wants colours that are not multiplied by their opacity.
			plain := func(v uint8) uint8 {
				if c.A == 0 {
					return 0
				}
				return uint8((int(v)*255 + int(c.A)/2) / int(c.A))
			}
			b = append(b, plain(c.B), plain(c.G), plain(c.R), c.A)
		}
	}
	return append(b, make([]byte, maskStride*size)...)
}
