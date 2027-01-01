package app

import (
	"bytes"
	"cullsnap/internal/analysis"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/disintegration/imaging"
)

// TestGetPersonPicture verifies that two people whose best photo is the same group
// photo get different pictures, and which photo is used.
func TestGetPersonPicture(t *testing.T) {
	a := newVLMTestApp(t)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbCache = cache
	folder := t.TempDir()
	add := func(name string, c color.Color) string {
		t.Helper()
		path := filepath.Join(folder, name)
		if err := imaging.Save(imaging.New(600, 400, c), path); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{
			PhotoPath: path, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
		}); err != nil {
			t.Fatal(err)
		}
		return path
	}
	person := func(label string) int64 {
		t.Helper()
		id, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: folder, Label: label})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	face := func(person int64, path string, x, size int) {
		t.Helper()
		if _, err := a.store.SaveFaceDetection(actor(a.store), &storage.FaceDetection{
			PhotoPath: path, ClusterID: &person, BboxX: x, BboxY: 20, BboxW: size, BboxH: size,
		}); err != nil {
			t.Fatal(err)
		}
	}
	picture := func(person int64) string {
		t.Helper()
		path, err := a.GetPersonPicture(int(person))
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	isGreen := func(path string) bool {
		t.Helper()
		img, err := imaging.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_, g, b, _ := img.At(80, 80).RGBA()
		return g > b
	}

	group, portrait := add("group.jpg", color.NRGBA{B: 200, A: 255}), add("portrait.jpg", color.NRGBA{G: 200, A: 255})
	mia, noah, nobody := person("Mia"), person("Noah"), person("Nobody")
	face(mia, group, 10, 20)
	face(noah, group, 100, 20)
	face(mia, portrait, 50, 90)

	if !isGreen(picture(mia)) {
		t.Error("the picture is not from the photo with the largest face")
	}
	if p := picture(noah); p == "" || isGreen(p) {
		t.Errorf("picture of a person who is only in a group photo = %q", p)
	}
	if p := picture(nobody); p != "" {
		t.Errorf("picture of a person without faces = %q", p)
	}

	// Another photo under the same name has other faces.
	if err := os.Chtimes(portrait, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if p := picture(mia); p == "" || isGreen(p) {
		t.Error("the picture is still from a photo that changed")
	}
	if err := os.Remove(group); err != nil {
		t.Fatal(err)
	}
	if p := picture(noah); p != "" {
		t.Errorf("picture from a deleted photo = %q", p)
	}
}

// TestGetPersonPictureSkipsSidewaysAnalysis verifies that a box found in a sideways
// photo is not cut from the upright one.
func TestGetPersonPictureSkipsSidewaysAnalysis(t *testing.T) {
	a := newVLMTestApp(t)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbCache = cache

	// A TIFF-based RAW that was held upright, with a preview.
	var preview bytes.Buffer
	if err := imaging.Encode(&preview, imaging.New(600, 400, color.NRGBA{G: 200, A: 255}), imaging.JPEG); err != nil {
		t.Fatal(err)
	}
	const previewStart = 8 + 2 + 3*12 + 4
	bo := binary.LittleEndian
	data := bo.AppendUint32([]byte("II*\x00"), 8)
	data = bo.AppendUint16(data, 3)
	for _, tag := range []struct {
		id, kind uint16
		value    int
	}{{0x0112, 3, 6}, {0x0201, 4, previewStart}, {0x0202, 4, preview.Len()}} {
		data = bo.AppendUint16(data, tag.id)
		data = bo.AppendUint16(data, tag.kind)
		data = bo.AppendUint32(data, 1)
		data = bo.AppendUint32(data, uint32(tag.value))
	}
	data = append(bo.AppendUint32(data, 0), preview.Bytes()...)
	photo := filepath.Join(t.TempDir(), "portrait.nef")
	if err := os.WriteFile(photo, data, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(photo)
	if err != nil {
		t.Fatal(err)
	}

	person, err := a.store.SaveFaceCluster(actor(a.store), &storage.FaceCluster{FolderPath: filepath.Dir(photo), Label: "Mia"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.SaveFaceDetection(actor(a.store), &storage.FaceDetection{
		PhotoPath: photo, ClusterID: &person, BboxX: 50, BboxY: 20, BboxW: 60, BboxH: 60,
	}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		provider string
		want     bool
	}{{"models", false}, {"models" + analysis.UprightMark, true}} {
		if err := a.store.SaveAIScore(actor(a.store), &storage.AIScore{
			PhotoPath: photo, Provider: tt.provider, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
		}); err != nil {
			t.Fatal(err)
		}
		picture, err := a.GetPersonPicture(int(person))
		if err != nil {
			t.Fatal(err)
		}
		if got := picture != ""; got != tt.want {
			t.Errorf("%q: has a picture = %v, want %v", tt.provider, got, tt.want)
		}
	}
}
