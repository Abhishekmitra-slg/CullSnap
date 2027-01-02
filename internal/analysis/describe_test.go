package analysis

import (
	"context"
	"cullsnap/internal/describe"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"errors"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/disintegration/imaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubModel is an engine that describes every photo, and ranks them as given,
// unless fail says why it can't.
type stubModel struct {
	vlm.VLMProvider
	fail            error
	described, rank int
}

func (m *stubModel) Name() string                  { return "stub" }
func (m *stubModel) Start(context.Context) error   { return nil }
func (m *stubModel) Stop(context.Context) error    { return nil }
func (m *stubModel) Health(context.Context) error  { return nil }
func (m *stubModel) ModelInfo() describe.ModelInfo { return describe.ModelInfo{Name: "stub"} }

func (m *stubModel) ScorePhoto(context.Context, describe.ScoreRequest) (*describe.VLMScore, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	m.described++
	return &describe.VLMScore{Aesthetic: 0.8, Explanation: "A photo", TokensUsed: 10}, nil
}

func (m *stubModel) RankPhotos(_ context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	m.rank++
	result := &describe.RankingResult{}
	for i, path := range req.PhotoPaths {
		result.Ranked = append(result.Ranked, describe.RankedPhoto{PhotoPath: path, Rank: i + 1})
	}
	return result, nil
}

// describingFixture is two scored photos of one person, and the model that describes them.
type describingFixture struct {
	*Descriptions
	model  *stubModel
	folder string
	photos []model.Photo
	by     trace.By
	events []string
}

func newDescribingFixture(t *testing.T) *describingFixture {
	t.Helper()
	engine, _ := newTestEngine(t)
	store, ok := engine.store.(*storage.SQLiteStore)
	require.True(t, ok)
	cache, err := cullImage.NewThumbCache(t.TempDir(), false)
	require.NoError(t, err)
	engine.thumbs = func() *cullImage.ThumbCache { return cache }
	stub := &stubModel{}
	engine.Manager().SetProvider(stub)

	f := &describingFixture{model: stub, folder: t.TempDir()}
	engine.work.SetEmitter(func(name string, _ ...any) { f.events = append(f.events, name) })
	f.by, err = store.Person()
	require.NoError(t, err)
	embedding := []byte{0, 0, 128, 63, 0, 0, 0, 0} // the vector (1, 0)
	for _, name := range []string{"1.png", "2.png"} {
		path := filepath.Join(f.folder, name)
		require.NoError(t, imaging.Save(imaging.New(40, 40, color.White), path))
		require.NoError(t, store.SaveAIScore(f.by, &storage.AIScore{PhotoPath: path, Provider: "model", SharpnessScore: 0.5, FaceCount: 1}))
		_, err = store.SaveFaceDetection(f.by, &storage.FaceDetection{PhotoPath: path, BboxW: 30, BboxH: 30, Embedding: embedding})
		require.NoError(t, err)
		f.photos = append(f.photos, model.Photo{Path: path})
	}
	results := newService(t)
	results.store = store
	require.Equal(t, 1, results.ClusterFaces(f.by, f.folder))
	f.Descriptions = NewDescriptions(DescriptionDeps{
		Work: engine.work, Store: store, Engine: engine, Results: results, UsageChanged: func() {},
	})
	return f
}

func TestDescribeAndRankHere(t *testing.T) {
	f := newDescribingFixture(t)
	require.ElementsMatch(t, f.photos, f.ToDescribe(f.folder, f.photos, nil))

	used := false
	plan := vlm.BuildExecutionPlan(len(f.photos), vlm.TierPower)
	described, ok := f.DescribeHere(t.Context(), f.folder, f.photos, plan, &used, trace.By{})
	assert.Equal(t, 2, described)
	assert.True(t, ok)
	assert.Equal(t, MissingDescriptions{}, f.CountMissing(f.folder, f.photos))
	assert.Empty(t, f.ToDescribe(f.folder, f.photos, nil))
	assert.Contains(t, f.events, "ai:photo-described")

	assert.Equal(t, 1, f.RankHere(t.Context(), f.folder, &used, trace.By{}))
	assert.Zero(t, f.RankHere(t.Context(), f.folder, &used, trace.By{}))
	assert.Equal(t, 1, f.model.rank, "the same photos are not compared twice")
}

func TestPhotosTheModelCannotDescribeAreGivenUp(t *testing.T) {
	f := newDescribingFixture(t)
	f.model.fail = errors.New("unreadable")
	plan := vlm.BuildExecutionPlan(len(f.photos), vlm.TierPower)
	for range MaxDescribeAttempts {
		used := false
		described, ok := f.DescribeHere(t.Context(), f.folder, f.photos, plan, &used, trace.By{})
		assert.Zero(t, described)
		assert.True(t, ok)
	}
	assert.Equal(t, MissingDescriptions{GivenUp: 2}, f.CountMissing(f.folder, f.photos))
	assert.Empty(t, f.Undescribed(f.folder))
}

func TestAStoppedEngineEndsTheStep(t *testing.T) {
	f := newDescribingFixture(t)
	f.model.fail = vlm.ErrEngineUnavailable
	used := false
	plan := vlm.BuildExecutionPlan(len(f.photos), vlm.TierPower)
	_, ok := f.DescribeHere(t.Context(), f.folder, f.photos, plan, &used, trace.By{})
	assert.False(t, ok)
	assert.Contains(t, f.events, "ai:step-failed")
	assert.Equal(t, MissingDescriptions{Retry: 2}, f.CountMissing(f.folder, f.photos), "the photos are not to blame")
}

// runRecorder keeps the runs that were started.
type runRecorder struct {
	DescriptionStore
	runs []trace.NewRun
}

func (r *runRecorder) StartRun(run trace.NewRun) (trace.By, error) {
	r.runs = append(r.runs, run)
	return r.DescriptionStore.StartRun(run)
}

// The record ties a description to the analysis that it was made in.
func TestDescribingIsPartOfItsAnalysisAndCounted(t *testing.T) {
	f := newDescribingFixture(t)
	recorder := &runRecorder{DescriptionStore: f.store}
	f.store = recorder
	counted := 0
	f.usageChanged = func() { counted++ }
	scoring, err := StartRun(recorder, trace.RunScore, OwnMaker("model"), f.folder, "", trace.By{})
	require.NoError(t, err)

	used := false
	plan := vlm.BuildExecutionPlan(len(f.photos), vlm.TierPower)
	f.DescribeHere(t.Context(), f.folder, f.photos, plan, &used, scoring)
	f.RankHere(t.Context(), f.folder, &used, scoring)

	require.Len(t, recorder.runs, 3)
	for _, run := range recorder.runs[1:] {
		assert.Equal(t, scoring.Run(), run.PartOf, "%s", run.Kind)
	}
	assert.Equal(t, 2, counted, "the window is told after each step")
}
