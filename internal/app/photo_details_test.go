package app

import (
	"cullsnap/internal/analysis"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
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
			require.NoError(t, a.store.SaveAIScore(actor(a.store), &tt.score))
			if tt.described != nil {
				tt.described.PhotoPath, tt.described.FolderPath = path, filepath.Dir(path)
				require.NoError(t, a.store.SaveVLMScore(actor(a.store), *tt.described))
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

// The model is named only where the folder holds descriptions of several.
func TestGetPhotoDetailsNamesTheModel(t *testing.T) {
	a := detailsApp(t)
	path := detailsJPEG(t, "a.jpg")
	other := filepath.Join(filepath.Dir(path), "b.jpg")
	require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path, SharpnessScore: 0.5}))
	describe := func(photo, model string) {
		require.NoError(t, a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{PhotoPath: photo, FolderPath: filepath.Dir(photo), ModelName: model}))
	}
	named := func() string {
		details, err := a.GetPhotoDetails(path)
		require.NoError(t, err)
		return details.AI.DescribedBy
	}

	describe(path, "gpt-6-luna")
	describe(other, "gpt-6-luna")
	assert.Empty(t, named())

	describe(other, "gemma")
	assert.Equal(t, "gpt-6-luna", named())
}

// Each result names who made it, also one from before the record.
func TestGetPhotoDetailsNamesTheMakers(t *testing.T) {
	tests := []struct {
		name      string
		sharpness float64
		described storage.VLMScoreRow
		// before says that the results were made before the record.
		before       bool
		wantMeasured string
		wantBy       ResultMaker
	}{
		{
			name: "one run of this computer", sharpness: 0.5,
			described:    storage.VLMScoreRow{ModelName: "gemma", Backend: "llamacpp"},
			wantMeasured: "own", wantBy: ResultMaker{Kind: "own", Name: "CullSnap", Model: "models"},
		},
		{
			name:      "described only, so nothing measured it",
			described: storage.VLMScoreRow{ModelName: "gpt", Backend: "openai"},
			wantBy:    ResultMaker{Kind: "own", Name: "CullSnap", Model: "models"},
		},
		{
			name: "from before the record, by a provider", sharpness: 0.5, before: true,
			described:    storage.VLMScoreRow{ModelName: "gpt", Backend: "openai"},
			wantMeasured: "own", wantBy: ResultMaker{Kind: "provider", Name: "OpenAI", Model: "gpt"},
		},
		{
			name: "from before the record, on this computer", sharpness: 0.5, before: true,
			described:    storage.VLMScoreRow{ModelName: "gemma", Backend: "mlx", ScoredAt: "2026-05-01 10:00:00"},
			wantMeasured: "own", wantBy: ResultMaker{Kind: "own", Name: "CullSnap", Model: "gemma", At: 1777629600000},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := detailsApp(t)
			path := detailsJPEG(t, "a.jpg")
			by, err := a.store.StartRun(trace.NewRun{Source: analysis.OwnMaker("models"), Kind: trace.RunScore, Dir: filepath.Dir(path)})
			require.NoError(t, err)
			require.NoError(t, a.store.SaveAIScore(by, &storage.AIScore{PhotoPath: path, SharpnessScore: tt.sharpness}))
			tt.described.PhotoPath, tt.described.FolderPath = path, filepath.Dir(path)
			require.NoError(t, a.store.SaveVLMScore(by, tt.described))
			if tt.before {
				change(t, a, `UPDATE ai_scores SET source_id = 0`)
				change(t, a, `UPDATE vlm_scores SET source_id = 0`)
			}

			details, err := a.GetPhotoDetails(path)

			require.NoError(t, err)
			require.NotNil(t, details.AI)
			if tt.wantMeasured == "" {
				assert.Nil(t, details.AI.Measured)
			} else {
				require.NotNil(t, details.AI.Measured)
				assert.Equal(t, tt.wantMeasured, details.AI.Measured.Kind)
				assert.Positive(t, details.AI.Measured.At)
			}
			require.NotNil(t, details.AI.Described)
			got := *details.AI.Described
			if tt.wantBy.At == 0 {
				got.At = 0
			}
			assert.Equal(t, tt.wantBy, got)
		})
	}
}

func TestGetPhotoHistory(t *testing.T) {
	a := detailsApp(t)
	path := detailsJPEG(t, "a.jpg")
	require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path, SharpnessScore: 0.5}))

	lines, err := a.GetPhotoHistory(path, 0)
	require.NoError(t, err)
	assert.Empty(t, lines, "the person did this, not AI")

	a.PathAllowed = func(string) bool { return false }
	_, err = a.GetPhotoHistory(path, 0)
	assert.ErrorContains(t, err, "not in a folder that is open")
}

func TestGetAIRuns(t *testing.T) {
	a := detailsApp(t)
	path := detailsJPEG(t, "a.jpg")
	by, err := a.store.StartRun(trace.NewRun{Source: analysis.OwnMaker("models"), Kind: trace.RunScore, Dir: filepath.Dir(path)})
	require.NoError(t, err)
	require.NoError(t, a.store.SaveAIScore(by, &storage.AIScore{PhotoPath: path, SharpnessScore: 0.5}))
	require.NoError(t, a.store.EndRun(by, trace.OutcomeDone, 1))

	runs, err := a.GetAIRuns(0)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "own", runs[0].Source)
	assert.Equal(t, 1, runs[0].Photos)
	assert.Positive(t, runs[0].At)
	photos, err := a.GetRunPhotos(runs[0].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{path}, photos)

	a.PathAllowed = func(string) bool { return false }
	photos, err = a.GetRunPhotos(runs[0].ID)
	require.NoError(t, err)
	assert.Empty(t, photos, "only of folders that are open")
}
