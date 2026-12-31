package shots

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShotMoving(t *testing.T) {
	pair := &Shot{
		Photo: "d/a.jpg", Companions: []string{"d/a.cr3"},
		LiveVideos: []string{"d/a.mov"},
		Sidecars:   []string{"d/a.MOV.xmp", "d/a.xmp", "d/a.cr3.xmp", "d/a.JPG.xmp"},
	}
	tests := []struct {
		name   string
		shot   *Shot
		photos []string
		want   []string
	}{
		{"nothing", pair, nil, nil},
		{"a file of another shot", pair, []string{"d/b.jpg"}, nil},
		{"all files", pair, []string{"d/a.cr3", "d/a.jpg"}, pair.Files()},
		{
			"only the RAW takes its edits", pair,
			[]string{"d/a.cr3"},
			[]string{"d/a.cr3", "d/a.xmp", "d/a.cr3.xmp"},
		},
		{
			"only the JPEG takes the video", pair,
			[]string{"d/a.jpg"},
			[]string{"d/a.jpg", "d/a.mov", "d/a.MOV.xmp", "d/a.JPG.xmp"},
		},
		{
			"one of two RAW files leaves the shared edits",
			&Shot{Photo: "d/a.jpg", Companions: []string{"d/a.cr2", "d/a.dng"}, Sidecars: []string{"d/a.xmp", "d/a.dng.xmp"}},
			[]string{"d/a.dng"},
			[]string{"d/a.dng", "d/a.dng.xmp"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.shot.Moving(tt.photos))
		})
	}
}

func TestEditsOf(t *testing.T) {
	videos := []string{"d/a.mov", "d/b.mov", "d/B.mov"}
	sidecars := []string{"d/A.MOV.xmp", "d/a.xmp", "d/b.mov.xmp", "d/b.MOV.xmp"}
	assert.Equal(t, []string{"d/A.MOV.xmp"}, EditsOf("d/a.mov", sidecars, videos))
	assert.Equal(t, []string{"d/b.mov.xmp"}, EditsOf("d/b.mov", sidecars, videos))
	assert.Empty(t, EditsOf("d/B.mov", sidecars, videos))
}
