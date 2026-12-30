package app

import (
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/storage"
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
		if err := a.store.SaveAIScore(&storage.AIScore{
			PhotoPath: path, FileSize: info.Size(), FileModified: info.ModTime().UnixNano(),
		}); err != nil {
			t.Fatal(err)
		}
		return path
	}
	person := func(label string) int64 {
		t.Helper()
		id, err := a.store.SaveFaceCluster(&storage.FaceCluster{FolderPath: folder, Label: label})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	face := func(person int64, path string, x, size int) {
		t.Helper()
		if _, err := a.store.SaveFaceDetection(&storage.FaceDetection{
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
