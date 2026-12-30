package heic

import (
	"bytes"
	"cullsnap/internal/video"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// useRealFFmpeg makes the tests decode with the FFmpeg on PATH.
func useRealFFmpeg(t *testing.T) {
	t.Helper()
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("ffmpeg is required in CI: %v", err)
		}
		t.Skipf("ffmpeg not on PATH: %v", err)
	}
	ffmpegPath = func() string { return path }
	t.Cleanup(func() { ffmpegPath = video.FFmpegPath })
}

func convert(t *testing.T, name string) image.Image {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.jpg")
	if err := ConvertToJPEG(filepath.Join("testdata", name), out, false); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func assertColor(t *testing.T, img image.Image, x, y int, want color.RGBA) {
	t.Helper()
	r, g, b, _ := img.At(x, y).RGBA()
	for i, diff := range []int{int(r>>8) - int(want.R), int(g>>8) - int(want.G), int(b>>8) - int(want.B)} {
		if diff < -12 || diff > 12 {
			t.Errorf("pixel %d,%d: channel %d of (%d %d %d), want %v", x, y, i, r>>8, g>>8, b>>8, want)
			return
		}
	}
}

// Phones store photos as tiles. FFmpeg alone returned only the first one, so photos
// with the same top left corner looked identical.
func TestConvertToJPEG_JoinsAllTiles(t *testing.T) {
	useRealFFmpeg(t)
	for name, tileColor := range map[string]func(i uint8) color.RGBA{
		"tiles.heic":             func(i uint8) color.RGBA { return color.RGBA{20 * i, 250 - 20*i, 60, 255} },
		"tiles-same-corner.heic": func(i uint8) color.RGBA { return color.RGBA{250 - 20*i, 60, 20 * i, 255} },
	} {
		t.Run(name, func(t *testing.T) {
			img := convert(t, name)
			// Four by three tiles of 128 pixels, cropped at the right and at the bottom.
			if size := img.Bounds().Size(); size != image.Pt(500, 370) {
				t.Fatalf("size %v, want 500x370", size)
			}
			for i := range uint8(12) {
				want := tileColor(i)
				if i == 0 {
					want = color.RGBA{40, 90, 200, 255}
				}
				assertColor(t, img, int(i%4)*128+60, int(i/4)*128+60, want)
			}
		})
	}
}

func TestConvertToJPEG_AppliesOrientation(t *testing.T) {
	useRealFFmpeg(t)
	red, green := color.RGBA{220, 30, 30, 255}, color.RGBA{30, 200, 30, 255}
	blue, yellow := color.RGBA{30, 30, 220, 255}, color.RGBA{230, 220, 40, 255}
	tests := []struct {
		name          string
		width, height int
		corners       [4]color.RGBA // top left, top right, bottom left, bottom right
	}{
		{"orientation-3.heic", 320, 192, [4]color.RGBA{yellow, blue, green, red}},
		{"orientation-5.heic", 192, 320, [4]color.RGBA{red, blue, green, yellow}},
		{"orientation-6.heic", 192, 320, [4]color.RGBA{blue, red, yellow, green}},
		{"orientation-8.heic", 192, 320, [4]color.RGBA{green, yellow, red, blue}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := convert(t, tt.name)
			if size := img.Bounds().Size(); size != image.Pt(tt.width, tt.height) {
				t.Fatalf("size %v, want %dx%d", size, tt.width, tt.height)
			}
			for i, want := range tt.corners {
				x, y := 20, 20
				if i%2 == 1 {
					x = tt.width - 20
				}
				if i/2 == 1 {
					y = tt.height - 20
				}
				assertColor(t, img, x, y, want)
			}
		})
	}
}

// A photo with a missing piece could look like another one, so there must be no result.
func TestConvertToJPEG_RejectsDamagedPhoto(t *testing.T) {
	useRealFFmpeg(t)
	valid, err := os.ReadFile(filepath.Join("testdata", "tiles.heic"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseContainer(valid)
	if err != nil {
		t.Fatal(err)
	}
	lastTile := c.extents[c.tiles[c.primary][11]][0]
	broken := bytes.Clone(valid)
	clear(broken[lastTile.offset+4 : lastTile.offset+lastTile.length])

	for name, data := range map[string][]byte{
		"cut off":      valid[:len(valid)-20],
		"only a start": valid[:40],
		"broken tile":  broken,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			src, out := filepath.Join(dir, "photo.heic"), filepath.Join(dir, "cache", "out.jpg")
			if err := os.WriteFile(src, data, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := ConvertToJPEG(src, out, false); err == nil {
				t.Error("expected an error")
			}
			left, err := os.ReadDir(filepath.Dir(out))
			if err != nil || len(left) != 0 {
				t.Errorf("expected no leftovers, got %v, %v", left, err)
			}
		})
	}
}

// Some tools save a JPEG under a .heic name.
func TestConvertToJPEG_AcceptsJPEGNamedHEIC(t *testing.T) {
	useRealFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.heic")
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, data.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ConvertToJPEG(src, filepath.Join(dir, "out.jpg"), false); err != nil {
		t.Fatal(err)
	}
}

func TestAddTransforms(t *testing.T) {
	clap := func(values ...int32) property {
		var body []byte
		for _, v := range values {
			body = binary.BigEndian.AppendUint32(body, uint32(v))
		}
		return property{kind: "clap", body: body}
	}
	turnLeft := property{kind: "irot", body: []byte{1}}
	tests := []struct {
		name       string
		properties []property
		want       string // empty if an error is expected
		size       image.Point
	}{
		{"crop in the center", []property{clap(60, 1, 40, 1, 0, 1, 0, 1)}, "crop=60:40:20:20:exact=1", image.Pt(60, 40)},
		{"crop at the left edge", []property{clap(60, 1, 80, 1, -20, 1, 0, 1)}, "crop=60:80:0:0:exact=1", image.Pt(60, 80)},
		{"half pixels", []property{clap(59, 1, 80, 1, -41, 2, 0, 1)}, "crop=59:80:0:0:exact=1", image.Pt(59, 80)},
		{"turn, then crop", []property{turnLeft, clap(80, 1, 50, 1, 0, 1, 0, 1)}, "transpose=2,crop=80:50:0:25:exact=1", image.Pt(80, 50)},
		{"crop outside", []property{clap(60, 1, 80, 1, 30, 1, 0, 1)}, "", image.Point{}},
		{"no denominator", []property{clap(60, 0, 80, 1, 0, 1, 0, 1)}, "", image.Point{}},
		{"all three", []property{clap(60, 1, 40, 1, 0, 1, 0, 1), turnLeft, {kind: "imir", body: []byte{1}}}, "crop=60:40:20:20:exact=1,transpose=2,hflip", image.Pt(40, 60)},
		{"two rotations", []property{turnLeft, turnLeft}, "", image.Point{}},
		{"two flips", []property{{kind: "imir", body: []byte{0}}, {kind: "imir", body: []byte{1}}}, "", image.Point{}},
		{"two crops", []property{clap(60, 1, 40, 1, 0, 1, 0, 1), clap(60, 1, 40, 1, 0, 1, 0, 1)}, "", image.Point{}},
		{"empty rotation", []property{{kind: "irot"}}, "", image.Point{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &container{properties: tt.properties, assigned: map[uint32][]int{}}
			for i := range tt.properties {
				c.assigned[0] = append(c.assigned[0], i)
			}
			p := &photo{width: 100, height: 80}
			err := c.addTransforms(p)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("expected an error, got %v", p.filters)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(p.filters, ","); got != tt.want || image.Pt(p.width, p.height) != tt.size {
				t.Errorf("got %s and %dx%d, want %s and %v", got, p.width, p.height, tt.want, tt.size)
			}
		})
	}
}

func box(kind string, content ...byte) []byte {
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(content))), kind...), content...)
}

// Entries that take no or little space must not let a small file use much memory.
func TestParsePhoto_SmallFileUsesLittleMemory(t *testing.T) {
	extents := []byte{0, 0, 0, 0, 0, 0} // version, flags, and no bytes for offsets and lengths
	extents = binary.BigEndian.AppendUint16(extents, 300)
	for range 300 {
		extents = append(extents, 0, 1, 0, 0, 0xff, 0xff) // item, file, 65535 extents
	}
	associations := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, 300)
	for range 300 {
		associations = append(associations, 0, 1, 255)
		associations = append(associations, bytes.Repeat([]byte{1}, 255)...)
	}
	entries := maxEntries + 1
	for name, content := range map[string][]byte{
		"extents":      box("iloc", extents...),
		"items":        box("iinf", append(make([]byte, 6), bytes.Repeat(box("infe", 2, 0, 0, 0, 0, 1, 0, 0, 'h', 'v', 'c', '1'), entries)...)...),
		"references":   box("iref", append(make([]byte, 4), bytes.Repeat(box("dimg", 0, 1, 0, 1, 0, 1), entries)...)...),
		"properties":   box("iprp", box("ipco", bytes.Repeat(box("free"), entries)...)...),
		"associations": box("iprp", box("ipma", associations...)...),
	} {
		t.Run(name, func(t *testing.T) {
			data := append(box("ftyp"), box("meta", append(make([]byte, 4), content...)...)...)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := parseContainer(data)
			runtime.ReadMemStats(&after)
			if err == nil {
				t.Error("expected an error")
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 100<<20 {
				t.Errorf("%d bytes allocated for a file of %d bytes", used, len(data))
			}
		})
	}
}

// The tiles repeat data that is in the file only once.
func TestAppendHEVC_LimitsStream(t *testing.T) {
	unit := append([]byte{0, 0x40, 0, 0}, make([]byte, 4<<20)...) // 4 MB
	c := &container{
		file:       unit,
		extents:    map[uint32][]extent{1: {{length: uint64(len(unit))}}},
		halfBytes:  3,
		properties: []property{{kind: "hvcC", body: append(make([]byte, 21), 3, 0)}},
		assigned:   map[uint32][]int{1: {0}},
	}
	var stream []byte
	var err error
	for range 3 {
		if stream, err = c.appendHEVC(stream, 1); err != nil {
			return
		}
	}
	t.Errorf("expected an error, got a stream of %d bytes", len(stream))
}

// A unit can hide another one that the decoder finds but the checks do not.
func TestAppendHEVC_RejectsHiddenUnits(t *testing.T) {
	const sei = 39 << 1
	config := func(unit []byte) []byte {
		body := append(make([]byte, 21), 3, 1, 0, 0, 1) // lengths of 4 bytes, one unit
		return append(append(body, 0, byte(len(unit))), unit...)
	}
	harmless := []byte{sei, 1, 0, 0, 3, 1, 0, 0}
	hidden := []byte{sei, 1, 0, 0, 1, unitSPS << 1, 1}
	tests := []struct {
		name           string
		settings, tile []byte
		wantErr        bool
	}{
		{"none", harmless, harmless, false},
		{"in the settings", hidden, harmless, true},
		{"in the image", harmless, hidden, true},
		{"at the end", harmless, hidden[:5], true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := append([]byte{0, 0, 0, byte(len(tt.tile))}, tt.tile...)
			c := &container{
				file:       data,
				extents:    map[uint32][]extent{1: {{length: uint64(len(data))}}},
				halfBytes:  3,
				properties: []property{{kind: "hvcC", body: config(tt.settings)}},
				assigned:   map[uint32][]int{1: {0}},
			}
			if _, err := c.appendHEVC(nil, 1); (err != nil) != tt.wantErr {
				t.Errorf("got error %v, want one: %v", err, tt.wantErr)
			}
		})
	}
}

func TestCheckDecodedSize(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		halfBytes     int
		want          bool
	}{
		{"200 MP phone, 4:2:0 with 8 bits", 16320, 12240, 3, true},
		{"102 MP medium format, 4:2:2 with 10 bits", 11648, 8736, 8, true},
		{"102 MP, 4:4:4 with 12 bits", 11648, 8736, 12, false},
		{"200 MP, 4:2:0 with 10 bits", 16320, 12240, 6, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkDecodedSize(tt.width*tt.height, tt.halfBytes); (err == nil) != tt.want {
				t.Errorf("got error %v, allowed should be %v", err, tt.want)
			}
		})
	}
}

// The picture data can claim another size than the file structure.
func TestConvertToJPEG_RejectsPictureAboveClaimedSize(t *testing.T) {
	useRealFFmpeg(t)
	data, err := os.ReadFile(filepath.Join("testdata", "orientation-3.heic"))
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, []byte("ispe"))
	binary.BigEndian.PutUint32(data[at+8:], 64)
	binary.BigEndian.PutUint32(data[at+12:], 64)
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.heic")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ConvertToJPEG(src, filepath.Join(dir, "out.jpg"), false); err == nil {
		t.Error("expected an error")
	}
}

// A small file can hold a picture that takes gigabytes when it is decoded.
func TestParsePhoto_LimitsDecodedSize(t *testing.T) {
	setSize := func(data []byte, width, height uint32) []byte {
		data = bytes.Clone(data)
		at := bytes.Index(data, []byte("ispe"))
		binary.BigEndian.PutUint32(data[at+8:], width)
		binary.BigEndian.PutUint32(data[at+12:], height)
		return data
	}
	single, err := os.ReadFile(filepath.Join("testdata", "orientation-3.heic"))
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []uint32{7000, 12000} {
		_, err := parsePhoto(setSize(single, size, size))
		if tooLarge := size*size > maxTilePixels; tooLarge != (err != nil) {
			t.Errorf("%d x %d: got error %v", size, size, err)
		}
	}
}

func TestPixelHalfBytes(t *testing.T) {
	// The start of the picture format up to the number of layers, then the given bits.
	build := func(bits string) []byte {
		all := "0100001000000001" + "0000" + "000" + "1" + strings.Repeat("01", 48) + "1" + bits
		for len(all)%8 != 0 {
			all += "0"
		}
		var data []byte
		for i := 0; i < len(all); i += 8 {
			b, err := strconv.ParseUint(all[i:i+8], 2, 8)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, byte(b))
		}
		return data
	}
	const size = "010" + "010" + "0" // width, height, no borders
	tests := []struct {
		name, bits string
		want       int // 0 if an error is expected
	}{
		{"gray, 8 bits", "1" + size + "1" + "1", 2},
		{"4:2:0, 8 bits", "010" + size + "1" + "1", 3},
		{"4:2:0, 10 bits", "010" + size + "011" + "011", 6},
		{"4:2:2, 10 bits", "011" + size + "011" + "011", 8},
		{"4:4:4, 12 bits", "00100" + "0" + size + "00101" + "00101", 12},
		{"4:2:0, 10 bits only for colors", "010" + size + "1" + "011", 6},
		{"unknown colors", "00101" + size + "1" + "1", 0},
		{"cut off", "010", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pixelHalfBytes(build(tt.bits))
			if got != tt.want || (err != nil) != (tt.want == 0) {
				t.Errorf("got %d, %v, want %d", got, err, tt.want)
			}
		})
	}
	for name, header := range map[string][2]byte{"layer 1": {unitSPS << 1, 1<<3 | 1}, "layer 32": {unitSPS<<1 | 1, 1}} {
		sps := build("010" + size + "1" + "1")
		sps[0], sps[1] = header[0], header[1]
		if _, err := pixelHalfBytes(sps); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// Photos come from anywhere, so no content may crash the app or exhaust its memory.
func FuzzParsePhoto(f *testing.F) {
	names, err := filepath.Glob(filepath.Join("testdata", "*.heic"))
	if err != nil || len(names) == 0 {
		f.Fatalf("no samples: %v", err)
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := parsePhoto(data)
		if err != nil {
			return
		}
		if p.width < 1 || p.height < 1 || p.columns*p.rows > maxTiles || len(p.stream) > len(data)+maxOverhead+100 {
			t.Errorf("unexpected photo: %dx%d, %dx%d tiles, %d bytes", p.width, p.height, p.columns, p.rows, len(p.stream))
		}
	})
}
