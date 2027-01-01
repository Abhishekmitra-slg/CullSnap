package app

import (
	"cullsnap/internal/analysis"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	stdimage "image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withoutModels takes away the models of this computer, as where they were never
// downloaded. The returned function brings them back.
func (f *cloudFixture) withoutModels() (restore func()) {
	registry, pipeline := f.a.registry, f.a.pipeline
	f.a.registry = scoring.NewRegistry()
	f.a.pipeline = scoring.NewPipeline(f.a.registry)
	return func() { f.a.registry, f.a.pipeline = registry, pipeline }
}

func TestCloudRunWithoutTheLocalModels(t *testing.T) {
	f := newCloudApp(t, 3)
	restore := f.withoutModels()
	require.Error(t, f.a.RunAIAnalysis(f.folder), "without a confirmed run nothing can be analyzed")

	est := f.estimate(scopeMissing)
	require.NotEmpty(t, est.ID, est.Problem)
	assert.True(t, est.NoModels)
	assert.Equal(t, 3, est.Photos)
	assert.Zero(t, est.Groups, "people can't be grouped, so none are compared")

	f.run(scopeMissing)
	assert.Empty(t, f.failures)
	assert.Equal(t, 3, f.sent())
	require.Len(t, f.described(), 3)
	rows, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.Empty(t, row.Provider)
		assert.Zero(t, row.SharpnessScore)
		assert.NotZero(t, row.FileModified)
	}
	results, err := f.a.GetAIResults(f.folder)
	require.NoError(t, err)
	require.Len(t, results.Scores, 3)
	assert.Positive(t, results.Scores[0].OverallScore, "the description makes the score")
	// The list of jobs is sent from a timer, which can still be running here.
	f.mu.Lock()
	for _, e := range f.events {
		assert.NotContains(t, e, `"clustering"`)
		assert.NotContains(t, e, `"scoring"`)
	}
	f.mu.Unlock()

	// Nothing is left, and nothing is sent twice.
	assert.Equal(t, "nothing", f.estimate(scopeMissing).Reason)

	// Once the models are there, the photos are measured and keep what was paid.
	restore()
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	assert.Len(t, f.described(), 3)
	rows, err = f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	for _, row := range rows {
		assert.NotEmpty(t, row.Provider)
	}
	assert.Equal(t, 3, f.sent())
}

// A photo that waits for its description shows no score.
func TestUnmeasuredRowsShowNoScore(t *testing.T) {
	f := newCloudApp(t, 1)
	f.withoutModels()
	path := filepath.Join(f.folder, "1.png")
	require.NoError(t, f.a.ensureScoreRow(actor(f.a.store), path))
	results, err := f.a.GetAIResults(f.folder)
	require.NoError(t, err)
	assert.Empty(t, results.Scores)
}

func TestCloudRunWithoutModelsAndAChangedPhoto(t *testing.T) {
	f := newCloudApp(t, 2)
	// 1.png was measured on this computer, 2.png never.
	measured, plain := filepath.Join(f.folder, "1.png"), filepath.Join(f.folder, "2.png")
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	require.NoError(t, f.a.store.SaveAIScore(actor(f.a.store), &storage.AIScore{
		PhotoPath: measured, Provider: "local:detector+quality", SharpnessScore: 0.9,
		FileSize: 1, FileModified: 1,
	}))
	f.withoutModels()
	require.NoError(t, f.a.store.SaveAIScore(actor(f.a.store), &storage.AIScore{PhotoPath: plain, FileSize: 1, FileModified: 1}))

	est := f.estimate(scopeMissing)
	require.NotEmpty(t, est.ID, est.Problem)
	assert.Equal(t, 1, est.Stale)
	assert.Equal(t, 1, est.Photos)
	f.run(scopeMissing)

	require.Len(t, f.described(), 1)
	assert.Equal(t, plain, f.described()[0].PhotoPath)
	kept, err := f.a.store.GetAIScore(measured)
	require.NoError(t, err)
	assert.Equal(t, "local:detector+quality", kept.Provider, "a result is never replaced")
	assert.Equal(t, 0.9, kept.SharpnessScore)

	// A described photo that is changed loses its description and gets a new one.
	require.NoError(t, os.Chtimes(plain, time.Now(), time.Now().Add(time.Hour)))
	f.run(scopeMissing)
	require.Len(t, f.described(), 1)
	assert.Equal(t, 2, f.sent())
}

func TestEnsureScoreRow(t *testing.T) {
	f := newCloudApp(t, 1)
	path := filepath.Join(f.folder, "1.png")
	require.Error(t, f.a.ensureScoreRow(actor(f.a.store), filepath.Join(f.folder, "gone.png")))

	require.NoError(t, f.a.ensureScoreRow(actor(f.a.store), path))
	require.NoError(t, f.a.store.AddDescribeFailures([]string{path}))
	require.NoError(t, f.a.ensureScoreRow(actor(f.a.store), path))
	row, err := f.a.store.GetAIScore(path)
	require.NoError(t, err)
	assert.Equal(t, 1, row.DescribeFailures, "a row of the same file is left alone")

	// The mark of a turned photo's row counts as no result.
	assert.True(t, analysis.Unmeasured(&storage.AIScore{Provider: analysis.UnmeasuredTurned}))
	assert.True(t, f.a.needsAnalysis(path))
}

// Describing everything again where the models can't work forgets nobody and
// outdates no score, as nothing could make them again.
func TestDescribeOnlyRunForgetsPeopleWhenAsked(t *testing.T) {
	f := newCloudApp(t, 2)
	f.samePerson()
	f.withoutModels()
	before, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	est := f.estimate(scopeAll)
	require.NotEmpty(t, est.ID, est.Problem)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{ForgetPeople: true}))
	f.wait()

	people, err := f.a.store.GetAllFaceClusters(f.folder)
	require.NoError(t, err)
	assert.Empty(t, people)
	rows, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	require.Len(t, rows, len(before))
	for i := range rows {
		assert.Equal(t, before[i].SharpnessScore, rows[i].SharpnessScore, "the measurements stay")
	}
	assert.Len(t, f.described(), 2)
}

func TestComparableScoresLeaveOutUnmeasuredPhotos(t *testing.T) {
	a := newVLMTestApp(t)
	const measured, described, other = "/photos/measured.jpg", "/photos/described.jpg", "/photos/other.jpg"
	require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: measured, Provider: "models", SharpnessScore: 0.8}))
	for path, score := range map[string]float64{described: 0.9, other: 0.4} {
		require.NoError(t, a.store.SaveAIScore(actor(a.store), &storage.AIScore{PhotoPath: path}))
		require.NoError(t, a.store.SaveVLMScore(actor(a.store), storage.VLMScoreRow{
			PhotoPath: path, FolderPath: "/photos", Aesthetic: score, Composition: score,
		}))
	}

	mixed := a.analysis.ComparableScores([]string{measured, described})
	assert.Contains(t, mixed, measured)
	assert.NotContains(t, mixed, described)

	alike := a.analysis.ComparableScores([]string{described, other})
	require.Len(t, alike, 2, "descriptions compare with each other")
	assert.Greater(t, alike[described], alike[other])
}

func TestDescribeOnlyRunKeepsPeopleAndScores(t *testing.T) {
	f := newCloudApp(t, 2)
	f.samePerson()
	f.withoutModels()
	est := f.estimate(scopeAll)
	require.NotEmpty(t, est.ID, est.Problem)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()

	people, err := f.a.store.GetAllFaceClusters(f.folder)
	require.NoError(t, err)
	assert.Len(t, people, 1)
	rows, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	for _, row := range rows {
		assert.NotEmpty(t, row.Provider)
	}
	assert.Len(t, f.described(), 2)
}

// The photos that the window shows are a scope of their own: any file of a shot
// stands for it, and a name outside the folder opens nothing.
func TestCloudRunOfShownPhotos(t *testing.T) {
	f := newCloudApp(t, 3)
	f.shown = []string{filepath.Join(f.folder, "2.png"), filepath.Join(t.TempDir(), "other.png")}

	est := f.estimate(scopeShown)
	assert.Equal(t, 1, est.Photos)
	assert.Equal(t, 1, est.ShownPhotos)
	assert.Equal(t, 3, est.MissingPhotos)
	f.run(scopeShown)

	assert.Equal(t, 1, f.sent())
	require.Len(t, f.described(), 1)
	assert.Equal(t, filepath.Join(f.folder, "2.png"), f.described()[0].PhotoPath)
	assert.Equal(t, "nothing", f.estimate(scopeShown).Reason)
}

// Either file of a RAW and JPEG pair stands for the pair, and naming nothing
// selects nothing.
func TestCloudRunOfShownPairs(t *testing.T) {
	f := newCloudApp(t, 2)
	jpg, raw := filepath.Join(f.folder, "1.jpg"), filepath.Join(f.folder, "1.cr3")
	require.NoError(t, os.Remove(filepath.Join(f.folder, "1.png")))
	require.NoError(t, imaging.Save(stdimage.NewGray(stdimage.Rect(0, 0, 40, 30)), jpg))
	require.NoError(t, os.WriteFile(raw, []byte("not a picture"), 0o600))

	assert.Equal(t, 0, f.estimate(scopeShown).Photos)
	for _, file := range []string{jpg, raw} {
		f.shown = []string{file}
		est := f.estimate(scopeShown)
		assert.Equal(t, 1, est.Photos, file)
		assert.Equal(t, 1, est.ShownPhotos, file)
	}
}
