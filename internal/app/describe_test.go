package app

import (
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/describe"
	"cullsnap/internal/image"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	stdimage "image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/disintegration/imaging"
)

// fakeDescriber describes photos until onPhoto returns an error. It ranks photos in
// the order that it gets them, unless rankErr is set.
type fakeDescriber struct {
	onPhoto  func() error
	requests int
	starts   int
	ranks    int
	rankErr  error
	onRank   func()
	stopped  bool
}

func (d *fakeDescriber) Name() string { return "fake" }
func (d *fakeDescriber) Start(context.Context) error {
	d.starts++
	d.stopped = false
	return nil
}

func (d *fakeDescriber) Stop(context.Context) error {
	d.stopped = true
	return nil
}

func (d *fakeDescriber) Health(context.Context) error {
	if d.stopped {
		return errors.New("not running")
	}
	return nil
}
func (d *fakeDescriber) ModelInfo() describe.ModelInfo { return describe.ModelInfo{Name: "fake"} }

func (d *fakeDescriber) ScorePhoto(ctx context.Context, _ describe.ScoreRequest) (*describe.VLMScore, error) {
	d.requests++
	if err := d.onPhoto(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &describe.VLMScore{Aesthetic: 0.8, Explanation: "A photo"}, nil
}

func (d *fakeDescriber) RankPhotos(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
	d.ranks++
	if d.onRank != nil {
		d.onRank()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.rankErr != nil {
		return nil, d.rankErr
	}
	result := &describe.RankingResult{}
	for i, path := range req.PhotoPaths {
		result.Ranked = append(result.Ranked, describe.RankedPhoto{PhotoPath: path, Rank: i + 1})
	}
	return result, nil
}

// newDescribingApp returns an app with a folder of photos, and what its last
// analysis reported.
func newDescribingApp(t *testing.T, describer *fakeDescriber, photos int) (a *App, folder string, end *analysis.AICompleteEvent, failure *string) {
	t.Helper()
	a, _ = newRunningApp(t)
	end, failure = new(analysis.AICompleteEvent), new(string)
	a.work.SetEmitter(func(name string, data ...any) {
		switch name {
		case "ai:step-failed":
			*failure, _ = data[0].(map[string]interface{})["error"].(string)
		case "ai:complete":
			*end = data[0].(analysis.AICompleteEvent)
		}
	})
	registry := scoring.NewRegistry()
	registry.Register(&fakeModel{name: "recognizer", available: true})
	useModels(a, registry)
	a.engine.Use(vlm.NewManager(vlm.DefaultManagerConfig(), nil), vlm.HardwareProfile{})
	a.engine.Manager().SetProvider(describer)
	cache, err := image.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbCache = cache

	folder = t.TempDir()
	for i := range photos {
		path := filepath.Join(folder, fmt.Sprintf("%d.png", i+1))
		if err := imaging.Save(stdimage.NewGray(stdimage.Rect(0, 0, 40, 30)), path); err != nil {
			t.Fatal(err)
		}
	}
	return a, folder, end, failure
}

// TestAnalysisDescribesWhatIsMissing covers runs that ended before every photo had a
// description. The photos have a score by then, so the next run has to find them.
func TestAnalysisDescribesWhatIsMissing(t *testing.T) {
	describer := &fakeDescriber{}
	a, folder, end, failure := newDescribingApp(t, describer, 4)
	a.engine.Use(a.engine.Manager(), vlm.HardwareProfile{Tier: vlm.TierBasic})
	run := func(onPhoto func(cancel context.CancelFunc) error) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		describer.requests, describer.starts, *failure = 0, 0, ""
		describer.onPhoto = func() error { return onPhoto(cancel) }
		*end = analysis.AICompleteEvent{Scored: -1}
		a.analyzer.Run(ctx, folder, nil)
	}
	check := func(when string, scored, described, undescribed, undescribable int, cancelled bool) {
		t.Helper()
		if end.Scored != scored || end.Described != described || end.Undescribed != undescribed ||
			end.Undescribable != undescribable || end.Cancelled != cancelled {
			t.Errorf("%s: %+v", when, *end)
		}
	}

	run(func(cancel context.CancelFunc) error {
		if describer.requests == 2 {
			cancel()
		}
		return nil
	})
	check("cancelled during the second photo", 4, 1, 3, 0, true)
	// What a stopped run described was used all the same.
	used, err := a.store.TokenUsageOfMonth(time.Now().Format("2006-01"))
	if err != nil {
		t.Fatal(err)
	}
	if len(used) != 1 || used[0].TotalPhotos != 1 {
		t.Errorf("use counted for the stopped run: %+v, want 1 photo", used)
	}
	// After a restart, only the saved results say that the run was not finished.
	results, err := a.GetAIResults(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(results.Undescribed) != 3 {
		t.Errorf("after the pause: Undescribed = %v, want 3 photos", results.Undescribed)
	}

	run(func(context.CancelFunc) error {
		if describer.requests == 2 {
			return vlm.ErrEngineUnavailable
		}
		return nil
	})
	check("engine gave up", 0, 1, 2, 0, false)

	run(func(context.CancelFunc) error {
		if describer.requests == 1 {
			return errors.New("unreadable answer")
		}
		return nil
	})
	check("one photo failed", 0, 1, 1, 0, false)

	broken := func(context.CancelFunc) error { return errors.New("unreadable answer") }
	run(broken)
	check("failed again", 0, 0, 1, 0, false)
	run(broken)
	check("failed too often", 0, 0, 0, 1, false)
	run(broken)
	if describer.requests != 0 {
		t.Error("a photo that keeps failing is tried forever")
	}
	if _, err := a.SetVLMCustomInstructions("Look at the light"); err != nil {
		t.Fatal(err)
	}
	run(broken)
	check("failed with new instructions", 0, 0, 1, 0, false)

	if err := a.store.ClearAllVLMData(actor(a.store)); err != nil {
		t.Fatal(err)
	}
	if err := a.store.ClearAllVLMData(actor(a.store)); err != nil {
		t.Fatal(err)
	}
	// The user stops the engine in Settings while a photo is described. It fails for
	// that photo, or still answers. Neither may start the engine for the next photo.
	for i, answer := range []error{errors.New("connection refused"), nil} {
		run(func(context.CancelFunc) error {
			if describer.requests < 2 {
				return nil
			}
			if err := a.engine.Manager().Stop(t.Context()); err != nil {
				t.Error(err)
			}
			return answer
		})
		when := fmt.Sprintf("stopped by the user, answer %v", answer)
		check(when, 0, 1+i, 3-2*i, 0, false)
		if describer.starts > 1 || !describer.stopped {
			t.Errorf("%s: the engine was started again", when)
		}
		if !strings.Contains(*failure, "was stopped") {
			t.Errorf("%s: message = %q", when, *failure)
		}
	}

	if err := a.store.ClearAllVLMData(actor(a.store)); err != nil {
		t.Fatal(err)
	}
	run(func(context.CancelFunc) error { return nil })
	check("after clearing the descriptions", 0, 4, 0, 0, false)

	// Reading damaged models takes long, so only the first run may find it out.
	if err := a.store.ClearAllVLMData(actor(a.store)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		run(func(context.CancelFunc) error {
			return fmt.Errorf("%w: %w", vlm.ErrEngineUnavailable, vlm.ErrSetupIncomplete)
		})
		if describer.requests != want || *failure == "" || *failure != a.engine.SetupIssue() {
			t.Errorf("damaged model: %d requests, want %d, message %q", describer.requests, want, *failure)
		}
	}
}

// TestAnalysisRanksPeople covers the ranking step on a computer that is fast enough.
func TestAnalysisRanksPeople(t *testing.T) {
	describer := &fakeDescriber{onPhoto: func() error { return nil }}
	a, folder, _, failure := newDescribingApp(t, describer, 5)
	a.engine.Use(a.engine.Manager(), vlm.HardwareProfile{Tier: vlm.TierPower})
	run := func(when string, wantRequests, wantPhotos int) {
		t.Helper()
		describer.requests, describer.ranks, describer.starts, *failure = 0, 0, 0, ""
		a.analyzer.Run(t.Context(), folder, nil)
		if describer.ranks != wantRequests {
			t.Errorf("%s: %d ranking requests, want %d", when, describer.ranks, wantRequests)
		}
		photos := 0
		rankings, err := a.GetVLMRankingsForFolder(folder)
		if err != nil {
			t.Fatal(err)
		}
		for i := range rankings {
			photos += len(rankings[i].Rankings)
		}
		if photos != wantPhotos {
			t.Errorf("%s: %d ranked photos, want %d", when, photos, wantPhotos)
		}
	}

	run("without people", 0, 0)
	for _, name := range []string{"1.png", "2.png"} {
		if _, err := a.store.SaveFaceDetection(actor(a.store), &storage.FaceDetection{
			PhotoPath: filepath.Join(folder, name), Embedding: embeddingBytes(personVector(0)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	describer.rankErr = errors.New("unreadable answer")
	run("failed the first time", 1, 0)
	run("failed before", 0, 0)
	describer.rankErr = nil
	instruct := func(text string) {
		t.Helper()
		if _, err := a.SetVLMCustomInstructions(text); err != nil {
			t.Fatal(err)
		}
	}
	instruct("Look at the light")
	run("new instructions", 1, 2)
	run("already ranked", 0, 2)

	instruct("Look at the eyes")
	describer.rankErr = errors.New("unreadable answer")
	run("failed after a ranking that worked", 1, 2)
	describer.rankErr = nil
	run("tried again", 1, 2)
	run("ranked again", 0, 2)

	// The user stops the engine while the last photo is described. Ranking is
	// another step, but may not start the engine again either.
	if err := a.store.ClearAllVLMData(actor(a.store)); err != nil {
		t.Fatal(err)
	}
	describer.onPhoto = func() error {
		if describer.requests == 5 {
			return a.engine.Manager().Stop(t.Context())
		}
		return nil
	}
	run("engine stopped after the last description", 0, 0)
	if describer.starts > 1 || !strings.Contains(*failure, "was stopped") {
		t.Errorf("engine starts = %d, message = %q", describer.starts, *failure)
	}
}
