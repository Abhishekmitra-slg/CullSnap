package analysis

import (
	"context"
	"cullsnap/internal/jobs"
	"cullsnap/internal/model"
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"cullsnap/internal/work"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cullImage "cullsnap/internal/image"

	"github.com/disintegration/imaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runnerFixture is a runner on a real database, with no model of its own yet.
type runnerFixture struct {
	*Runner
	db *storage.SQLiteStore
}

func newRunnerFixture(t *testing.T) *runnerFixture {
	t.Helper()
	engine, running := newTestEngine(t)
	db, ok := engine.store.(*storage.SQLiteStore)
	require.True(t, ok)
	thumbs := func() *cullImage.ThumbCache { return nil }
	results := New(Deps{
		Store:       db,
		Weights:     scoring.DefaultWeights,
		Thumbs:      thumbs,
		PathAllowed: func(string) bool { return true },
		FullPicture: func() PictureSource { return nil },
		Undescribed: func(string) []string { return nil },
	})
	runtimeDir := t.TempDir()
	r := NewRunner(RunnerDeps{
		Work:    engine.work,
		Store:   db,
		Jobs:    engine.jobs,
		Layout:  func() (paths.Layout, error) { return paths.Layout{Runtime: runtimeDir}, nil },
		Thumbs:  thumbs,
		Engine:  engine,
		Results: results,
		Descriptions: NewDescriptions(DescriptionDeps{
			Work: engine.work, Store: db, Engine: engine, Results: results, UsageChanged: func() {},
		}),
		CloudActive: func() bool { return false },
		Blocked:     func() error { return nil },
	})
	t.Cleanup(func() { running.Store(false) })
	return &runnerFixture{Runner: r, db: db}
}

func actor(store interface{ Person() (trace.By, error) }) trace.By {
	by, err := store.Person()
	if err != nil {
		panic(err)
	}
	return by
}

func TestEnsureScoreRow(t *testing.T) {
	r := newRunnerFixture(t)
	folder := t.TempDir()
	path := filepath.Join(folder, "1.png")
	require.NoError(t, imaging.Save(image.NewGray(image.Rect(0, 0, 40, 40)), path))
	r.Use(scoring.NewRegistry(), scoring.NewPipeline(scoring.NewRegistry()))
	require.Error(t, r.EnsureScoreRow(actor(r.db), filepath.Join(folder, "gone.png")))

	require.NoError(t, r.EnsureScoreRow(actor(r.db), path))
	require.NoError(t, r.db.AddDescribeFailures([]string{path}))
	require.NoError(t, r.EnsureScoreRow(actor(r.db), path))
	row, err := r.db.GetAIScore(path)
	require.NoError(t, err)
	assert.Equal(t, 1, row.DescribeFailures, "a row of the same file is left alone")

	// The mark of a turned photo's row counts as no result.
	assert.True(t, Unmeasured(&storage.AIScore{Provider: UnmeasuredTurned}))
	assert.True(t, r.needsAnalysis(path))
}

// scoringFixture is a runner with fake models and a folder of photos.
func scoringFixture(t *testing.T, photos int) (r *runnerFixture, folder string, sent *sentEvents) {
	t.Helper()
	r = newRunnerFixture(t)
	registry := scoring.NewRegistry()
	registry.Register(&failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection})
	registry.Register(&failingModel{fakeModel: fakeModel{name: "recognizer", available: true}, category: scoring.CategoryRecognition})
	r.Use(registry, scoring.NewPipeline(registry))
	folder = t.TempDir()
	for i := range photos {
		require.NoError(t, imaging.Save(image.NewGray(image.Rect(0, 0, 300, 200)), filepath.Join(folder, fmt.Sprintf("%d.png", i))))
	}
	sent = &sentEvents{}
	r.work.SetEmitter(sent.add)
	return r, folder, sent
}

type sentEvents struct {
	mu       sync.Mutex
	complete []AICompleteEvent
	failed   []string
}

func (s *sentEvents) add(name string, data ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch name {
	case "ai:complete":
		if event, ok := data[0].(AICompleteEvent); ok {
			s.complete = append(s.complete, event)
		}
	case "ai:error":
		if event, ok := data[0].(map[string]interface{}); ok {
			s.failed = append(s.failed, fmt.Sprint(event["error"]))
		}
	}
}

// fakePaidRun records what an analysis asks of a paid run.
type fakePaidRun struct {
	prepare      error
	describeOnly bool
	described    int
	ended        atomic.Bool
}

func (*fakePaidRun) Register(context.CancelFunc) {}
func (p *fakePaidRun) Prepare() error            { return p.prepare }
func (p *fakePaidRun) DescribeOnly() bool        { return p.describeOnly }
func (p *fakePaidRun) Result() *AIPaidResult     { return &AIPaidResult{} }
func (p *fakePaidRun) End(*jobs.Handle)          { p.ended.Store(true) }
func (p *fakePaidRun) Describe(context.Context, string, trace.By) (int, int, MissingDescriptions, []model.Photo) {
	p.described++
	return p.described, 0, MissingDescriptions{}, nil
}

func waitForRun(t *testing.T, r *runnerFixture) {
	t.Helper()
	require.Eventually(t, func() bool { return !r.Running() }, time.Minute, time.Millisecond)
}

func TestBeginAnalyzesAFolder(t *testing.T) {
	r, folder, sent := scoringFixture(t, 2)
	require.NoError(t, r.Begin(folder, nil))
	waitForRun(t, r)
	require.NoError(t, r.Begin(folder, nil), "a second run skips what is scored")
	waitForRun(t, r)

	require.Len(t, sent.complete, 2, "failures: %v", sent.failed)
	assert.Equal(t, 2, sent.complete[0].Scored)
	assert.Equal(t, 2, sent.complete[0].Faces)
	assert.Equal(t, 1, sent.complete[0].Clusters)
	assert.Zero(t, sent.complete[1].Scored)
	scores, err := r.db.GetAIScoresForFolder(folder)
	require.NoError(t, err)
	assert.Len(t, scores, 2)
}

func TestBeginWithAPaidRun(t *testing.T) {
	for name, tt := range map[string]struct {
		paid              *fakePaidRun
		described, scored int
		failed            bool
	}{
		"scores and describes":  {paid: &fakePaidRun{}, described: 1, scored: 1},
		"only describes":        {paid: &fakePaidRun{describeOnly: true}, described: 1},
		"can't mark what to do": {paid: &fakePaidRun{prepare: errors.New("disk full")}, failed: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, folder, sent := scoringFixture(t, 1)
			require.NoError(t, r.Begin(folder, tt.paid))
			waitForRun(t, r)

			assert.True(t, tt.paid.ended.Load())
			assert.Equal(t, tt.described, tt.paid.described)
			if tt.failed {
				assert.NotEmpty(t, sent.failed)
				assert.Empty(t, sent.complete)
				return
			}
			require.Len(t, sent.complete, 1, "failures: %v", sent.failed)
			assert.Equal(t, tt.scored, sent.complete[0].Scored)
			assert.NotNil(t, sent.complete[0].Paid)
		})
	}
}

func TestAnalysisThatCannotRun(t *testing.T) {
	t.Run("blocked", func(t *testing.T) {
		r, folder, _ := scoringFixture(t, 1)
		blocked := errors.New("the photos are being moved")
		r.blocked = func() error { return blocked }
		assert.ErrorIs(t, r.Begin(folder, nil), blocked)
		assert.False(t, r.Running())
	})
	t.Run("the app closes", func(t *testing.T) {
		r, folder, _ := scoringFixture(t, 1)
		r.work.Close()
		paid := &fakePaidRun{}
		assert.ErrorIs(t, r.Begin(folder, paid), work.ErrShuttingDown)
		assert.False(t, r.Running())
		assert.True(t, paid.ended.Load())
	})
	t.Run("no photos", func(t *testing.T) {
		r, folder, sent := scoringFixture(t, 0)
		require.NoError(t, r.Begin(folder, nil))
		waitForRun(t, r)
		assert.Equal(t, []string{"No photos found in this folder"}, sent.failed)
	})
	t.Run("canceled", func(t *testing.T) {
		r, folder, sent := scoringFixture(t, 1)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r.Run(ctx, folder, nil)
		assert.Equal(t, []string{"Analysis cancelled"}, sent.failed)
		r.Cancel() // with nothing to cancel
	})
}

func TestStartWithoutModels(t *testing.T) {
	r := newRunnerFixture(t)
	require.False(t, r.LocalScoring())
	assert.Equal(t, &AIScoringStatus{Enabled: true}, r.Status(true))
	require.Error(t, r.Download(t.Context()))

	r.Start(t.TempDir())
	status := r.Status(true)
	assert.False(t, status.HasModels)
	assert.Positive(t, status.MissingBytes)
	assert.NotEmpty(t, status.Plugins)
	assert.ErrorContains(t, r.Preflight(false, false), "analysis is off")
	assert.NoError(t, r.Preflight(true, true))

	first := r.registry
	r.Start(t.TempDir())
	assert.Same(t, first, r.registry, "a reloaded window keeps the models")
}

func TestWeights(t *testing.T) {
	r := newRunnerFixture(t)
	defaults := r.Weights()
	require.NoError(t, r.SetWeights(AIWeightsConfig{Sharpness: 1}), "also before there are models")

	registry := scoring.NewRegistry()
	r.Use(registry, scoring.NewPipeline(registry))
	r.loadWeights()
	assert.InDelta(t, 1, r.Weights().Sharpness, 1e-9, "the saved weights are read")
	r.ResetWeights()
	assert.Equal(t, defaults, r.Weights())
	require.NoError(t, r.SetWeights(AIWeightsConfig{Face: 2, Aesthetic: 2}))
	assert.InDelta(t, 0.5, r.ScoreWeights().Face, 1e-9)
}

// waitingPaidRun describes until its analysis is stopped.
type waitingPaidRun struct {
	fakePaidRun
	describing chan struct{}
}

func (p *waitingPaidRun) Describe(ctx context.Context, _ string, _ trace.By) (int, int, MissingDescriptions, []model.Photo) {
	close(p.describing)
	<-ctx.Done()
	return 0, 0, MissingDescriptions{}, nil
}

// Two analyses of one folder would write results at once.
func TestANewAnalysisStopsTheEarlierOne(t *testing.T) {
	r, folder, sent := scoringFixture(t, 1)
	earlier := &waitingPaidRun{describing: make(chan struct{})}
	require.NoError(t, r.Begin(folder, earlier))
	<-earlier.describing

	require.NoError(t, r.Begin(folder, nil))
	waitForRun(t, r)

	require.Len(t, sent.complete, 2, "failures: %v", sent.failed)
	assert.True(t, earlier.ended.Load())
}

// With a provider chosen, the model of this computer stays out.
func TestRunLeavesDescribingToTheChosenProvider(t *testing.T) {
	for name, cloud := range map[string]bool{"no provider": false, "a provider": true} {
		t.Run(name, func(t *testing.T) {
			r, folder, sent := scoringFixture(t, 1)
			stub := &stubModel{}
			r.engine.Use(r.engine.Manager(), vlm.HardwareProfile{Tier: vlm.TierPower})
			r.engine.Manager().SetProvider(stub)
			cache, err := cullImage.NewThumbCache(t.TempDir(), false)
			require.NoError(t, err)
			r.engine.thumbs = func() *cullImage.ThumbCache { return cache }
			r.cloudActive = func() bool { return cloud }

			require.NoError(t, r.Begin(folder, nil))
			waitForRun(t, r)

			require.Len(t, sent.complete, 1, "failures: %v", sent.failed)
			assert.Equal(t, !cloud, stub.described > 0)
		})
	}
}

// unloadingModel counts how often its memory is freed.
type unloadingModel struct {
	failingModel
	unloaded atomic.Int32
}

func (m *unloadingModel) Unload() { m.unloaded.Add(1) }

// The model that describes photos needs the memory of those that score them.
func TestScoringFreesItsModels(t *testing.T) {
	r, folder, _ := scoringFixture(t, 1)
	detector := &unloadingModel{failingModel: failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection}}
	registry := scoring.NewRegistry()
	registry.Register(detector)
	r.Use(registry, scoring.NewPipeline(registry))

	require.NoError(t, r.Begin(folder, nil))
	waitForRun(t, r)

	assert.Equal(t, int32(1), detector.unloaded.Load())
}

func TestStartReadsTheSavedWeights(t *testing.T) {
	r := newRunnerFixture(t)
	require.NoError(t, r.SetWeights(AIWeightsConfig{Sharpness: 1}))

	r.Start(t.TempDir())

	assert.InDelta(t, 1, r.Weights().Sharpness, 1e-9)
}

func TestBeginIdleLeavesARunningAnalysisAlone(t *testing.T) {
	r, folder, sent := scoringFixture(t, 2)

	stop, err := r.BeginIdle(folder)
	require.NoError(t, err)
	waitForRun(t, r)
	assert.False(t, stop(), "an analysis that ended can't be stopped")
	require.Len(t, sent.complete, 1, "failures: %v", sent.failed)
	assert.Equal(t, 2, sent.complete[0].Scored, "the folder that was named")

	// Another one counts, as while it runs.
	require.NoError(t, r.count())
	defer r.running.Add(-1)
	require.NoError(t, err)
	_, err = r.BeginIdle(folder)
	require.ErrorIs(t, err, ErrBusy)
}
