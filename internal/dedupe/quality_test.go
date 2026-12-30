package dedupe

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func createBlurryImage(path string, width, height int) error {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// Solid color = 0 variance (blurry/smooth)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{100, 100, 100, 255})
		}
	}
	return saveImg(path, img)
}

func createSharpImage(path string, width, height int) error {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// Checkerboard = high variance (sharp edges)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if (x/10+y/10)%2 == 0 {
				img.Set(x, y, color.RGBA{255, 255, 255, 255})
			} else {
				img.Set(x, y, color.RGBA{0, 0, 0, 255})
			}
		}
	}
	return saveImg(path, img)
}

func saveImg(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: 100})
}

func TestCalculateLaplacianVariance(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "dedupe-quality-")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	blurryPath := filepath.Join(tmpDir, "blurry.jpg")
	sharpPath := filepath.Join(tmpDir, "sharp.jpg")

	if err := createBlurryImage(blurryPath, 100, 100); err != nil {
		t.Fatalf("Failed to create blurry image: %v", err)
	}
	if err := createSharpImage(sharpPath, 100, 100); err != nil {
		t.Fatalf("Failed to create sharp image: %v", err)
	}

	blurryVar, err := CalculateLaplacianVariance(blurryPath, "")
	if err != nil {
		t.Fatalf("CalculateLaplacianVariance failed for blurry: %v", err)
	}

	sharpVar, err := CalculateLaplacianVariance(sharpPath, "")
	if err != nil {
		t.Fatalf("CalculateLaplacianVariance failed for sharp: %v", err)
	}

	if sharpVar <= blurryVar {
		t.Errorf("Expected sharp image variance (%f) to be > blurry image variance (%f)", sharpVar, blurryVar)
	}
}

// scoresFavoring gives one photo the best AI score and all others the worst.
func scoresFavoring(best string) AIScoreFunc {
	return func(paths []string) map[string]float64 {
		scores := make(map[string]float64, len(paths))
		for _, path := range paths {
			scores[path] = 0
			if path == best {
				scores[path] = 1
			}
		}
		return scores
	}
}

func TestFindBestPhotos(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "dedupe-best-")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	blurryPath := filepath.Join(tmpDir, "blurry.jpg")
	sharpPath := filepath.Join(tmpDir, "sharp.jpg")

	if err := createBlurryImage(blurryPath, 100, 100); err != nil {
		t.Fatalf("Failed to create test image: %v", err)
	}
	if err := createSharpImage(sharpPath, 100, 100); err != nil {
		t.Fatalf("Failed to create test image: %v", err)
	}

	// Create a duplicate group with one sharp and one blurry photo.
	// Hash is required by FindBestPhotos.
	blurryHash, _ := hashImage(blurryPath)
	sharpHash, _ := hashImage(sharpPath)

	group := &DuplicateGroup{
		Photos: []*PhotoInfo{
			{Path: blurryPath, Hash: blurryHash, GroupID: blurryPath},
			{Path: sharpPath, Hash: sharpHash, GroupID: blurryPath},
		},
	}

	err = FindBestPhotos(context.Background(), []*DuplicateGroup{group}, "", nil, nil)
	if err != nil {
		t.Fatalf("FindBestPhotos failed: %v", err)
	}

	if !group.Photos[1].IsUnique {
		t.Errorf("Expected sharp photo to be selected as best (Unique)")
	}
	if group.Photos[0].IsUnique {
		t.Errorf("Expected blurry photo to be marked as duplicate (!Unique)")
	}
}

// A downscaled copy looks as sharp as the original once both are reduced to a
// thumbnail, so thumbnail scores alone must not decide which photo is kept.
func TestFindBestPhotos_KeepsOriginalOverHigherScoringCopy(t *testing.T) {
	tests := []struct {
		name          string
		originalWidth int
		companions    []string
		copyWidth     int
	}{
		{name: "smaller copy", originalWidth: 1600, copyWidth: 800},
		{name: "larger JPEG without the RAW", originalWidth: 400, companions: []string{"original.cr3"}, copyWidth: 1600},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			originalPath := filepath.Join(dir, "original.jpg")
			copyPath := filepath.Join(dir, "copy.jpg")
			// The copy scores higher: sharp edges against a flat image.
			if err := createBlurryImage(originalPath, tt.originalWidth, tt.originalWidth*3/4); err != nil {
				t.Fatal(err)
			}
			if err := createSharpImage(copyPath, tt.copyWidth, tt.copyWidth*3/4); err != nil {
				t.Fatal(err)
			}

			original := &PhotoInfo{Path: originalPath, Companions: tt.companions}
			group := &DuplicateGroup{Photos: []*PhotoInfo{{Path: copyPath}, original}}
			for _, p := range group.Photos {
				hash, err := hashImage(p.Path)
				if err != nil {
					t.Fatal(err)
				}
				p.Hash = hash
			}

			if err := FindBestPhotos(context.Background(), []*DuplicateGroup{group}, "", nil, nil); err != nil {
				t.Fatal(err)
			}
			if group.Keeper() != original {
				t.Errorf("kept %v, want the original", group.Keeper())
			}
		})
	}
}

// Compression noise can make a recompressed copy score higher than the original.
func TestFindBestPhotos_KeepsOriginalOverRecompressedCopy(t *testing.T) {
	dir := t.TempDir()
	const width, height = 600, 400
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.Gray{Y: uint8(60 + x*100/width + (x/40+y/40)%2*40)})
		}
	}
	save := func(name string, quality int) *PhotoInfo {
		path := filepath.Join(dir, name)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, buf.String())
		hash, err := hashImage(path)
		if err != nil {
			t.Fatal(err)
		}
		return &PhotoInfo{Path: path, Hash: hash}
	}
	fileSize := func(photo *PhotoInfo) float64 {
		info, err := os.Stat(photo.Path)
		if err != nil {
			t.Fatal(err)
		}
		return float64(info.Size())
	}
	keeper := func(photos ...*PhotoInfo) *PhotoInfo {
		// The first photo gets the best score.
		aiScore := scoresFavoring(photos[0].Path)
		group := &DuplicateGroup{Photos: photos}
		if err := FindBestPhotos(context.Background(), []*DuplicateGroup{group}, "", nil, aiScore); err != nil {
			t.Fatal(err)
		}
		return group.Keeper()
	}

	recompressed, original := save("copy.jpg", 40), save("original.JPG", 95)
	if got := keeper(recompressed, original); got != original {
		t.Errorf("kept %s, want the original", got.Path)
	}

	// A different shot is not a copy, however small its file is.
	draw.Draw(img, image.Rect(300, 150, 330, 180), image.Black, image.Point{}, draw.Src)
	otherShot := save("other.jpg", 40)
	if got := keeper(otherShot, original); got != otherShot {
		t.Errorf("kept %s, want the better shot", got.Path)
	}

	// Burst shots can differ in a detail that is too small to notice here, such as
	// closed eyes. Their files are about the same size, so the score decides.
	draw.Draw(img, image.Rect(300, 150, 330, 180), image.White, image.Point{}, draw.Src)
	larger := save("eyes-closed.jpg", 95)
	draw.Draw(img, image.Rect(310, 160, 313, 162), image.NewUniform(color.Gray{Y: 225}), image.Point{}, draw.Src)
	better := save("eyes-open.jpg", 92)
	if share := fileSize(better) / fileSize(larger); share >= 1 || share < 0.75 {
		t.Fatalf("the better shot has %.2f of the other's size, want slightly less", share)
	}
	if got := keeper(better, larger); got != better {
		t.Errorf("kept %s, want the better burst shot", got.Path)
	}

	// If one file is much smaller, a detail of 1% of the width still tells them apart.
	draw.Draw(img, image.Rect(310, 160, 316, 163), image.NewUniform(color.Gray{Y: 180}), image.Point{}, draw.Src)
	better = save("eyes-open-small.jpg", 40)
	if share := fileSize(better) / fileSize(larger); share > maxRecompressedSizeShare {
		t.Fatalf("the better shot has %.2f of the other's size, want a small file", share)
	}
	if got := keeper(better, larger); got != better {
		t.Errorf("kept %s, want the better burst shot with the small file", got.Path)
	}
}

func TestIsRecompressedCopy_IgnoresRAW(t *testing.T) {
	grid := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	small := &photoScores{photo: &PhotoInfo{Path: "a.cr2"}, pixels: math.MaxInt, fileSize: 1, grid: grid}
	large := &photoScores{photo: &PhotoInfo{Path: "b.cr2"}, pixels: math.MaxInt, fileSize: 100, grid: grid}
	if isRecompressedCopy(small, large) {
		t.Error("a RAW file counts as a recompressed copy")
	}
}
