package app

import (
	"cullsnap/internal/storage"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detailsApp is an app that takes every folder for open.
func detailsApp(t *testing.T) *App {
	t.Helper()
	a := photoInfoApp(t)
	a.PathAllowed = func(string) bool { return true }
	return a
}

func detailsJPEG(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(file, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil))
	require.NoError(t, file.Close())
	return path
}

func TestGetPhotoDetails(t *testing.T) {
	a := detailsApp(t)
	path := detailsJPEG(t, "a.jpg")

	details, err := a.GetPhotoDetails(path)

	require.NoError(t, err)
	assert.Equal(t, "a.jpg", details.Name)
	assert.Equal(t, filepath.Dir(path), details.Folder)
	assert.Positive(t, details.Size)
	assert.Equal(t, 40, details.Width)
	assert.Equal(t, 30, details.Height)
	assert.True(t, details.DateFromFile, "the picture has no capture time")
	assert.NotEmpty(t, details.TakenAt)
	assert.Empty(t, details.Camera)
	assert.Empty(t, details.RatingFile)
	assert.Nil(t, details.AI, "not analyzed")

	_, err = a.GetPhotoDetails(filepath.Join(t.TempDir(), "gone.jpg"))
	require.Error(t, err)
}

func TestGetPhotoDetailsOnlyInOpenFolders(t *testing.T) {
	path := detailsJPEG(t, "a.jpg")
	tests := []struct {
		name    string
		allowed func(string) bool
	}{
		{name: "not set up"},
		{name: "another folder", allowed: func(string) bool { return false }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := photoInfoApp(t)
			a.PathAllowed = tt.allowed

			_, err := a.GetPhotoDetails(path)

			require.ErrorContains(t, err, "not in a folder that is open")
		})
	}
}

func TestGetPhotoDetailsOfADamagedFile(t *testing.T) {
	a := detailsApp(t)
	path := filepath.Join(t.TempDir(), "broken.cr3")
	require.NoError(t, os.WriteFile(path, []byte("not a photo"), 0o600))

	details, err := a.GetPhotoDetails(path)

	require.NoError(t, err, "what the file system says is still shown")
	assert.Equal(t, int64(11), details.Size)
	assert.Zero(t, details.Width)
}

func TestGetPhotoDetailsAIOpinion(t *testing.T) {
	tests := []struct {
		name       string
		score      storage.AIScore
		described  *storage.VLMScoreRow
		wantFace   float64
		wantIssues []string
		wantText   string
	}{
		{
			name:       "face sharpness left over without a face is not a part",
			score:      storage.AIScore{SharpnessScore: 0.5, BestFaceSharpness: 0.9},
			wantIssues: []string{},
		},
		{
			name:       "a face",
			score:      storage.AIScore{SharpnessScore: 0.5, FaceCount: 1, BestFaceSharpness: 0.9},
			wantFace:   0.9,
			wantIssues: []string{},
		},
		{
			name:       "described",
			score:      storage.AIScore{SharpnessScore: 0.5},
			described:  &storage.VLMScoreRow{Explanation: " A <b>boat</b>. It is dark. ", Issues: `["dark"]`},
			wantIssues: []string{"dark"},
			wantText:   "A <b>boat</b>. It is dark.",
		},
		{
			name:       "issues saved as plain text",
			score:      storage.AIScore{SharpnessScore: 0.5},
			described:  &storage.VLMScoreRow{Issues: "blurred"},
			wantIssues: []string{"blurred"},
		},
		{
			name:       "no issues",
			score:      storage.AIScore{SharpnessScore: 0.5},
			described:  &storage.VLMScoreRow{Issues: "null"},
			wantIssues: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := detailsApp(t)
			path := detailsJPEG(t, "a.jpg")
			tt.score.PhotoPath = path
			require.NoError(t, a.store.SaveAIScore(&tt.score))
			if tt.described != nil {
				tt.described.PhotoPath, tt.described.FolderPath = path, filepath.Dir(path)
				require.NoError(t, a.store.SaveVLMScore(*tt.described))
			}

			details, err := a.GetPhotoDetails(path)

			require.NoError(t, err)
			require.NotNil(t, details.AI)
			assert.InDelta(t, tt.wantFace, details.AI.Face, 1e-9)
			assert.InDelta(t, 0.5, details.AI.Sharpness, 1e-9)
			assert.Positive(t, details.AI.Overall)
			assert.Equal(t, tt.wantIssues, details.AI.Issues)
			assert.Equal(t, tt.wantText, details.AI.Description)
		})
	}
}

func TestRatingFileState(t *testing.T) {
	tests := []struct {
		name    string
		off     bool
		waiting bool
		row     *storage.RatingSidecar
		want    string
	}{
		{name: "nothing known"},
		{name: "saved", row: &storage.RatingSidecar{Rating: 3}, want: "saved"},
		{name: "conflict", row: &storage.RatingSidecar{Problem: storage.SidecarConflict}, want: "conflict"},
		{name: "waiting wins", waiting: true, row: &storage.RatingSidecar{Problem: storage.SidecarFailed}, want: "waiting"},
		{name: "files are not written", off: true, row: &storage.RatingSidecar{Rating: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := detailsApp(t)
			cfg := *a.config()
			cfg.RatingsInXMP = !tt.off
			a.settings.current.Store(&cfg)
			if tt.row != nil {
				tt.row.PhotoPath, tt.row.SidecarPath = "/p/a.cr3", "/p/a.xmp"
				require.NoError(t, a.store.SaveRatingSidecar(*tt.row))
			}
			if tt.waiting {
				a.ratingFiles.waiting = map[string]waitingRating{"/p/a.cr3": {}}
			}
			assert.Equal(t, tt.want, a.ratingFileState("/p/a.cr3"))
		})
	}
}
