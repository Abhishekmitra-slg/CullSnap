package image

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// claimJPEGSize changes the size in the header of a JPEG.
func claimJPEGSize(t *testing.T, data []byte, width, height uint16) []byte {
	t.Helper()
	data = bytes.Clone(data)
	i := bytes.Index(data, []byte{0xFF, 0xC0}) // start of frame: length, precision, height, width
	if i < 0 {
		t.Fatal("no frame header")
	}
	binary.BigEndian.PutUint16(data[i+5:], height)
	binary.BigEndian.PutUint16(data[i+7:], width)
	return data
}

func TestDecode_RejectsHugeClaimedSize(t *testing.T) {
	var jpg, pngData bytes.Buffer
	small := image.NewGray(image.Rect(0, 0, 16, 16))
	if err := jpeg.Encode(&jpg, small, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngData, small); err != nil {
		t.Fatal(err)
	}
	// PNG: 8 byte signature, then the header chunk: length, "IHDR", width, height, bit
	// depth, color type, ..., checksum. Zeros after the end of the picture are ignored.
	claimPNGSize := func(width, height uint32, bits, colorType byte, padding int) []byte {
		data := append(bytes.Clone(pngData.Bytes()), make([]byte, padding)...)
		binary.BigEndian.PutUint32(data[16:], width)
		binary.BigEndian.PutUint32(data[20:], height)
		data[24], data[25] = bits, colorType
		binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
		return data
	}

	padded := append(claimJPEGSize(t, jpg.Bytes(), 65000, 65000), make([]byte, 10<<20)...)
	for name, data := range map[string][]byte{
		"PNG over the limit":              claimPNGSize(60000, 60000, 8, 0, 10<<20),
		"PNG too short, gray":             claimPNGSize(20000, 20000, 1, 0, 0),
		"PNG too short, 16-bit color":     claimPNGSize(20000, 20000, 16, 6, 1<<20),
		"very narrow PNG":                 claimPNGSize(1, 20000, 8, 0, 1<<20),
		"very flat PNG":                   claimPNGSize(20000, 1, 8, 0, 1<<20),
		"JPEG over the limit":             padded,
		"JPEG too short for what it says": claimJPEGSize(t, jpg.Bytes(), 20000, 20000),
	} {
		if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: got %v, want ErrTooLarge", name, err)
		}
	}

	path := filepath.Join(t.TempDir(), "huge.jpg")
	if err := os.WriteFile(path, claimJPEGSize(t, jpg.Bytes(), 20000, 20000), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := GetThumbnail(path); !errors.Is(err, ErrTooLarge) {
		t.Errorf("GetThumbnail: got %v, want ErrTooLarge", err)
	}
}

func TestDecode_AllowsLargePlainPictures(t *testing.T) {
	// One color compresses best, so this is the closest a real JPEG gets to the limit.
	const width, height = 1500, 1000
	var gray, ycbcr bytes.Buffer
	if err := jpeg.Encode(&gray, image.NewGray(image.Rect(0, 0, width, height)), &jpeg.Options{Quality: 1}); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&ycbcr, image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420), &jpeg.Options{Quality: 1}); err != nil {
		t.Fatal(err)
	}
	pictures := map[string][]byte{"gray JPEG": gray.Bytes(), "color JPEG": ycbcr.Bytes()}
	bounds := image.Rect(0, 0, width, height)
	for name, img := range map[string]image.Image{
		"one-bit PNG":      image.NewPaletted(bounds, color.Palette{color.Black, color.White}),
		"gray PNG":         image.NewGray(bounds),
		"16-bit gray PNG":  image.NewGray16(bounds),
		"color PNG":        image.NewNRGBA(bounds),
		"16-bit color PNG": image.NewNRGBA64(bounds),
	} {
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		pictures[name] = buf.Bytes()
	}
	for name, data := range pictures {
		img, err := Decode(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if img.Bounds().Dx() != width || img.Bounds().Dy() != height {
			t.Errorf("%s: got %v", name, img.Bounds())
		}
	}
}

func TestDecodeUpright(t *testing.T) {
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, image.NewGray(image.Rect(0, 0, 40, 20)), nil); err != nil {
		t.Fatal(err)
	}
	// An EXIF segment that only says "turn right by 90 degrees".
	exif := "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	data := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(exif) + 2)}, exif...)
	data = append(data, plain.Bytes()[2:]...)

	img, err := DecodeUpright(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if size := img.Bounds().Size(); size != image.Pt(20, 40) {
		t.Errorf("size %v, want 20x40", size)
	}
}
