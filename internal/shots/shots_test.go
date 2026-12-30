package shots

import (
	"reflect"
	"testing"
)

func TestGroupShots(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  [][]string
	}{
		{"pair", []string{"d/IMG_1.CR3", "d/IMG_1.JPG"}, [][]string{{"d/IMG_1.JPG", "d/IMG_1.CR3"}}},
		{"names differ in case", []string{"d/IMG_1.nef", "d/img_1.jpeg"}, [][]string{{"d/img_1.jpeg", "d/IMG_1.nef"}}},
		{"two RAW formats with a JPEG", []string{"d/a.cr2", "d/a.dng", "d/a.jpg"}, [][]string{{"d/a.jpg", "d/a.cr2", "d/a.dng"}}},
		{"other folder", []string{"d/a.cr2", "e/a.jpg"}, [][]string{{"d/a.cr2"}, {"e/a.jpg"}}},
		{"other name", []string{"d/a.cr2", "d/a_1.jpg"}, [][]string{{"d/a.cr2"}, {"d/a_1.jpg"}}},
		{"RAW formats without a JPEG", []string{"d/a.cr2", "d/a.dng"}, [][]string{{"d/a.cr2"}, {"d/a.dng"}}},
		{"JPEG names without a RAW", []string{"d/a.jpeg", "d/a.jpg"}, [][]string{{"d/a.jpeg"}, {"d/a.jpg"}}},
		{"PNG is not part of a pair", []string{"d/a.cr2", "d/a.jpg", "d/a.png"}, [][]string{{"d/a.jpg", "d/a.cr2"}, {"d/a.png"}}},
		{"HEIC of a RAW", []string{"d/IMG_1.DNG", "d/IMG_1.HEIC"}, [][]string{{"d/IMG_1.HEIC", "d/IMG_1.DNG"}}},
		{"HEIC and JPEG of a RAW", []string{"d/a.cr2", "d/a.heif", "d/a.jpg"}, [][]string{{"d/a.jpg", "d/a.heif", "d/a.cr2"}}},
		{"HEIC and JPEG without a RAW", []string{"d/a.heic", "d/a.jpg"}, [][]string{{"d/a.heic"}, {"d/a.jpg"}}},
		{"no files", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got [][]string
			for _, p := range groupShots(tt.paths) {
				got = append(got, p.Files())
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAttachSidecars(t *testing.T) {
	tests := []struct {
		name       string
		photos     []string
		sidecars   []string
		otherFiles []string
		want       map[string][]string // photo path to its edit files
	}{
		{
			name: "Adobe name with a pair", photos: []string{"d/a.cr3", "d/a.jpg"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{"d/a.jpg": {"d/a.xmp"}},
		},
		{
			name: "darktable names for both files of a pair", photos: []string{"d/a.CR3", "d/a.jpg"},
			sidecars: []string{"d/a.cr3.xmp", "d/a.jpg.xmp"}, want: map[string][]string{"d/a.jpg": {"d/a.cr3.xmp", "d/a.jpg.xmp"}},
		},
		{
			name: "single JPEG, name differs in case", photos: []string{"d/A.JPG"},
			sidecars: []string{"d/a.XMP"}, want: map[string][]string{"d/A.JPG": {"d/a.XMP"}},
		},
		{
			name: "RAW wins over PNG and video", photos: []string{"d/a.cr3", "d/a.png"}, otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{"d/a.cr3": {"d/a.xmp"}},
		},
		{
			name: "unclear: JPEG and video", photos: []string{"d/a.jpg"}, otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "unclear: two separate RAWs", photos: []string{"d/a.cr2", "d/a.dng"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "belongs to a video", otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "photo of the edit file is gone", photos: []string{"d/a.jpg"},
			sidecars: []string{"d/a.cr3.xmp"}, want: map[string][]string{},
		},
		{
			name: "names differ only in case", photos: []string{"d/A.jpg", "d/a.jpg"},
			sidecars: []string{"d/A.jpg.xmp", "d/a.jpg.xmp"},
			want:     map[string][]string{"d/A.jpg": {"d/A.jpg.xmp"}, "d/a.jpg": {"d/a.jpg.xmp"}},
		},
		{
			name: "unclear: case matches neither photo", photos: []string{"d/IMG.jpg", "d/img.jpg"},
			sidecars: []string{"d/Img.jpg.xmp"}, want: map[string][]string{},
		},
		{
			name: "unclear: JPEG and a type the app does not know", photos: []string{"d/a.jpg"}, otherFiles: []string{"d/a.tif"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "other folder", photos: []string{"d/a.jpg"},
			sidecars: []string{"e/a.xmp", "e/a.jpg.xmp"}, want: map[string][]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			photos := groupShots(tt.photos)
			attachSidecars(photos, tt.sidecars, tt.otherFiles)
			got := map[string][]string{}
			for _, p := range photos {
				if len(p.Sidecars) > 0 {
					got[p.Photo] = p.Sidecars
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
