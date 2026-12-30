package app

import (
	"context"
	"cullsnap/internal/image"
	"cullsnap/internal/scoring"
	"cullsnap/internal/vlm"
	"errors"
	"fmt"
	stdimage "image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/disintegration/imaging"
)

// fakeDescriber describes photos until onPhoto returns an error. It never ranks.
type fakeDescriber struct {
	onPhoto  func() error
	requests int
	starts   int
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
func (d *fakeDescriber) ModelInfo() vlm.ModelInfo { return vlm.ModelInfo{Name: "fake"} }

func (d *fakeDescriber) ScorePhoto(ctx context.Context, _ vlm.ScoreRequest) (*vlm.VLMScore, error) {
	d.requests++
	if err := d.onPhoto(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &vlm.VLMScore{Aesthetic: 0.8, Explanation: "A photo"}, nil
}

func (d *fakeDescriber) RankPhotos(context.Context, vlm.RankRequest) (*vlm.RankingResult, error) {
	return nil, errors.New("not used")
}

// TestAnalysisDescribesWhatIsMissing covers runs that ended before every photo had a
// description. The photos have a score by then, so the next run has to find them.
func TestAnalysisDescribesWhatIsMissing(t *testing.T) {
	a, _ := newRunningApp(t)
	var end AICompleteEvent
	var failure string
	a.emitEvent = func(name string, data ...any) {
		if name == "ai:step-failed" {
			failure, _ = data[0].(map[string]interface{})["error"].(string)
		}
		if name == "ai:complete" {
			end = data[0].(AICompleteEvent)
		}
	}
	registry := scoring.NewRegistry()
	registry.Register(&fakeModel{name: "recognizer", available: true})
	a.registry = registry
	a.pipeline = scoring.NewPipeline(registry)
	describer := &fakeDescriber{}
	a.vlmManager = vlm.NewManager(vlm.DefaultManagerConfig(), nil)
	a.vlmManager.SetProvider(describer)
	a.vlmHWProfile.Tier = vlm.TierBasic
	cache, err := image.NewThumbCache(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.thumbCache = cache

	folder := t.TempDir()
	for _, name := range []string{"1.png", "2.png", "3.png", "4.png"} {
		if err := imaging.Save(stdimage.NewGray(stdimage.Rect(0, 0, 40, 30)), filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	run := func(onPhoto func(cancel context.CancelFunc) error) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		describer.requests, describer.starts, failure = 0, 0, ""
		describer.onPhoto = func() error { return onPhoto(cancel) }
		end = AICompleteEvent{Scored: -1}
		a.runAIAnalysisPipeline(ctx, folder)
	}
	check := func(when string, scored, described, undescribed, undescribable int, cancelled bool) {
		t.Helper()
		if end.Scored != scored || end.Described != described || end.Undescribed != undescribed ||
			end.Undescribable != undescribable || end.Cancelled != cancelled {
			t.Errorf("%s: %+v", when, end)
		}
	}

	run(func(cancel context.CancelFunc) error {
		if describer.requests == 2 {
			cancel()
		}
		return nil
	})
	check("cancelled during the second photo", 4, 1, 3, 0, true)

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

	if err := a.store.ClearAllVLMData(); err != nil {
		t.Fatal(err)
	}
	if err := a.store.ClearAllVLMData(); err != nil {
		t.Fatal(err)
	}
	// The user stops the engine in Settings while a photo is described. It fails for
	// that photo, or still answers. Neither may start the engine for the next photo.
	for i, answer := range []error{errors.New("connection refused"), nil} {
		run(func(context.CancelFunc) error {
			if describer.requests < 2 {
				return nil
			}
			if err := a.vlmManager.Stop(t.Context()); err != nil {
				t.Error(err)
			}
			return answer
		})
		when := fmt.Sprintf("stopped by the user, answer %v", answer)
		check(when, 0, 1+i, 3-2*i, 0, false)
		if describer.starts > 1 || !describer.stopped {
			t.Errorf("%s: the engine was started again", when)
		}
		if !strings.Contains(failure, "was stopped") {
			t.Errorf("%s: message = %q", when, failure)
		}
	}

	if err := a.store.ClearAllVLMData(); err != nil {
		t.Fatal(err)
	}
	run(func(context.CancelFunc) error { return nil })
	check("after clearing the descriptions", 0, 4, 0, 0, false)

	// Reading damaged models takes long, so only the first run may find it out.
	if err := a.store.ClearAllVLMData(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		run(func(context.CancelFunc) error {
			return fmt.Errorf("%w: %w", vlm.ErrEngineUnavailable, vlm.ErrSetupIncomplete)
		})
		if describer.requests != want || failure != vlmSetupIssueMessage {
			t.Errorf("damaged model: %d requests, want %d, message %q", describer.requests, want, failure)
		}
	}
}
