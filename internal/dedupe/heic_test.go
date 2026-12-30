package dedupe

import (
	"context"
	"crypto/md5"
	"cullsnap/internal/heic"
	"cullsnap/internal/logger"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/disintegration/imaging"
)

// heicFolder is a folder with photos and the thumbnail cache of the app. HEIC files
// get their thumbnail there, so that the tests need no decoder.
type heicFolder struct {
	t           *testing.T
	dir, thumbs string
}

func newHEICFolder(t *testing.T) *heicFolder {
	t.Helper()
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	return &heicFolder{t: t, dir: t.TempDir(), thumbs: t.TempDir()}
}

func saveJPEG(t *testing.T, path string, img image.Image, quality int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func (f *heicFolder) addJPEG(name string, picture image.Image) {
	f.t.Helper()
	saveJPEG(f.t, filepath.Join(f.dir, name), picture, 90)
}

// addJPEGNamedHEIC adds a JPEG with the name of a HEIC, as some tools do.
func (f *heicFolder) addJPEGNamedHEIC(name string, picture image.Image) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	saveJPEG(f.t, path, picture, 90)
	f.addThumbnail(path, picture)
}

// addThumbnail puts the thumbnail of a HEIC into the cache.
func (f *heicFolder) addThumbnail(path string, picture image.Image) {
	f.t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		f.t.Fatal(err)
	}
	saveJPEG(f.t, filepath.Join(f.thumbs, heic.CacheKey(path, info.ModTime())+".jpg"), imaging.Resize(picture, 300, 0, imaging.Box), 80)
}

// addCR3 adds a RAW whose content starts like that of a HEIC. Its thumbnail is in the
// cache too.
func (f *heicFolder) addCR3(name string, picture image.Image) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	writeFile(f.t, path, "\x00\x00\x00\x18ftypcrx \x00\x00\x00\x01crx isom")
	info, err := os.Stat(path)
	if err != nil {
		f.t.Fatal(err)
	}
	key := md5.Sum([]byte(fmt.Sprintf("%s_%d", path, info.ModTime().UnixNano())))
	saveJPEG(f.t, filepath.Join(f.thumbs, fmt.Sprintf("%x.jpg", key)), imaging.Resize(picture, 300, 0, imaging.Box), 80)
}

// addHEIC adds a HEIC of 500x370 pixels that looks like the picture. Without a
// picture, it cannot be decoded.
func (f *heicFolder) addHEIC(name string, picture image.Image) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if picture == nil {
		writeFile(f.t, path, "\x00\x00\x00\x08ftyp damaged")
		return
	}
	data, err := os.ReadFile(filepath.Join("..", "heic", "testdata", "tiles.heic"))
	if err != nil {
		f.t.Fatal(err)
	}
	writeFile(f.t, path, string(data))
	f.addThumbnail(path, picture)
}

// scan returns the names of the kept and of the moved photos.
func (f *heicFolder) scan() (kept, moved []string) {
	f.t.Helper()
	groups, err := FindDuplicates(context.Background(), f.dir, 8, f.thumbs, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	groups, err = SelectKeepers(context.Background(), groups, 8, f.thumbs, nil, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, group := range groups {
		for _, photo := range group.Photos {
			for _, file := range photo.Files() {
				if name := filepath.Base(file); photo.IsUnique {
					kept = append(kept, name)
				} else {
					moved = append(moved, name)
				}
			}
		}
	}
	slices.Sort(kept)
	slices.Sort(moved)
	return kept, moved
}

// testPicture draws soft areas, since photos have no hard edges, that depend on the seed.
func testPicture(width, height, seed int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			column, row := x*8/width, y*8/height
			v := uint8((column*column*seed + row*31*seed) % 200) //nolint:gosec // below 200
			img.Set(x, y, color.RGBA{v, v + 20, v + 40, 255})
		}
	}
	return imaging.Blur(img, float64(width)/100)
}

func TestFindDuplicates_HEIC(t *testing.T) {
	picture, other := testPicture(500, 370, 17), testPicture(500, 370, 58)
	tests := []struct {
		name        string
		add         func(f *heicFolder)
		kept, moved []string
	}{
		{
			"HEIC and its converted JPEG",
			// The sharpness score alone would prefer the JPEG.
			func(f *heicFolder) {
				f.addHEIC("IMG_1.HEIC", imaging.Blur(picture, 1.5))
				f.addJPEG("IMG_1.jpg", picture)
			},
			[]string{"IMG_1.HEIC"},
			[]string{"IMG_1.jpg"},
		},
		{
			"larger JPEG",
			func(f *heicFolder) { f.addHEIC("a.heic", picture); f.addJPEG("b.jpg", testPicture(1000, 740, 17)) },
			[]string{"b.jpg"},
			[]string{"a.heic"},
		},
		{
			"small JPEG named HEIC",
			func(f *heicFolder) {
				f.addJPEGNamedHEIC("small.heic", testPicture(250, 185, 17))
				f.addJPEG("original.jpg", picture)
			},
			[]string{"original.jpg"},
			[]string{"small.heic"},
		},
		{
			"JPEG named HEIC with the same size",
			// It is not the original of the other JPEG, so the sharper one is kept.
			func(f *heicFolder) {
				f.addJPEGNamedHEIC("a.heic", imaging.Blur(picture, 1.5))
				f.addJPEG("b.jpg", picture)
			},
			[]string{"b.jpg"},
			[]string{"a.heic"},
		},
		{
			"HEIC and a JPEG named HEIC",
			func(f *heicFolder) {
				f.addJPEGNamedHEIC("a.heic", picture)
				f.addHEIC("b.heic", picture)
			},
			[]string{"b.heic"},
			[]string{"a.heic"},
		},
		{
			"JPEG and RAW against a RAW alone",
			// The scores decide, and they prefer the sharper one.
			func(f *heicFolder) {
				f.addJPEG("IMG_1.JPG", picture)
				f.addCR3("IMG_1.CR3", picture)
				f.addCR3("IMG_2.CR3", imaging.Blur(picture, 1.5))
			},
			[]string{"IMG_1.CR3", "IMG_1.JPG"},
			[]string{"IMG_2.CR3"},
		},
		{
			"JPEG and RAW against HEIC and RAW",
			func(f *heicFolder) {
				f.addJPEG("IMG_1.JPG", picture)
				f.addCR3("IMG_1.CR3", picture)
				f.addHEIC("IMG_2.HEIC", imaging.Blur(picture, 1.5))
				f.addCR3("IMG_2.CR3", picture)
			},
			[]string{"IMG_1.CR3", "IMG_1.JPG"},
			[]string{"IMG_2.CR3", "IMG_2.HEIC"},
		},
		{
			"different photos",
			func(f *heicFolder) { f.addHEIC("a.heic", picture); f.addHEIC("b.heif", other) },
			[]string{"a.heic", "b.heif"},
			nil,
		},
		{
			"HEIC and JPEG of a RAW",
			func(f *heicFolder) {
				f.addHEIC("IMG_1.HEIC", picture)
				f.addJPEG("IMG_1.JPG", picture)
				writeFile(f.t, filepath.Join(f.dir, "IMG_1.CR2"), "raw")
				writeFile(f.t, filepath.Join(f.dir, "IMG_1.xmp"), "edits")
				f.addHEIC("copy.heic", picture)
			},
			[]string{"IMG_1.CR2", "IMG_1.HEIC", "IMG_1.JPG", "IMG_1.xmp"},
			[]string{"copy.heic"},
		},
		{
			"HEIC that cannot be decoded",
			func(f *heicFolder) { f.addHEIC("a.heic", nil); f.addJPEG("a.jpg", picture); f.addJPEG("b.jpg", other) },
			[]string{"a.jpg", "b.jpg"},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newHEICFolder(t)
			tt.add(f)
			if kept, moved := f.scan(); !reflect.DeepEqual(kept, tt.kept) || !reflect.DeepEqual(moved, tt.moved) {
				t.Errorf("kept %v and moved %v, want %v and %v", kept, moved, tt.kept, tt.moved)
			}
		})
	}
}

// Without a decoder, a shot is compared by its next file instead of being skipped.
func TestHashPhoto_UsesNextFile(t *testing.T) {
	f := newHEICFolder(t)
	f.addHEIC("a.heic", nil)
	f.addJPEG("a.jpg", testPicture(500, 370, 17))
	heicPath, jpegPath := filepath.Join(f.dir, "a.heic"), filepath.Join(f.dir, "a.jpg")
	photo := &PhotoInfo{Path: heicPath, Companions: []string{jpegPath}}
	if err := hashPhoto(photo, f.thumbs); err != nil {
		t.Fatal(err)
	}
	if photo.Hash == nil || photo.Path != jpegPath || !reflect.DeepEqual(photo.Companions, []string{heicPath}) {
		t.Errorf("unexpected photo: %+v", photo)
	}
}

// The RAW is the original, and a HEIC of unknown size must not look like a small copy.
func TestPixelCount_HEIC(t *testing.T) {
	f := newHEICFolder(t)
	f.addHEIC("a.heic", testPicture(500, 370, 17))
	f.addHEIC("unknown.heic", nil)
	known := pixelCount(&PhotoInfo{Path: filepath.Join(f.dir, "a.heic")})
	unknown := pixelCount(&PhotoInfo{Path: filepath.Join(f.dir, "unknown.heic")})
	withRAW := pixelCount(&PhotoInfo{Path: filepath.Join(f.dir, "a.heic"), Companions: []string{"a.dng"}})
	if known != 500*370 || unknown <= 400_000_000 || float64(unknown) >= minKeeperPixelShare*float64(withRAW) {
		t.Errorf("got %d, %d with unknown size, %d with a RAW", known, unknown, withRAW)
	}
}
