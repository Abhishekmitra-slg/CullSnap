package app

import (
	"bytes"
	"context"
	"cullsnap/internal/analysis"
	"cullsnap/internal/jobs"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"cullsnap/internal/vlm"
	"encoding/base64"
	"encoding/json"
	"fmt"
	stdimage "image"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

const (
	testKey     = "sk-" + "UNIQUEMARKER0123456789abcdefXYZ" // made up; split so that secret scanners pass it
	probeAnswer = `{"leftShape":"circle","leftColour":"red","rightShape":"square","rightColour":"blue"}`
	// Reads as a description and as a ranking of two photos.
	goodAnswer = `{"aesthetic":0.8,"composition":0.7,"expression":0.6,"technical_quality":0.9,"scene_type":"portrait",` +
		`"issues":[],"explanation":"Sharp","ranked":[{"rank":1,"photo_index":1,"score":0.9,"notes":"a"},` +
		`{"rank":2,"photo_index":2,"score":0.4,"notes":"b"}]}`
)

// hurriedClock never makes a test wait: a wait passes as soon as it is asked for.
type hurriedClock struct {
	mu     sync.Mutex
	now    time.Time
	onWait func() // called as a wait begins
}

func (c *hurriedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *hurriedClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	onWait := c.onWait
	c.mu.Unlock()
	if onWait != nil {
		onWait()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

type cloudFixture struct {
	t      *testing.T
	a      *App
	folder string
	// shown are the photos the window names, for the scope of that name.
	shown  []string
	clock  *hurriedClock
	server *llmtest.Server
	id     string

	local    *fakeDescriber
	mu       sync.Mutex
	events   []string
	failures []string
}

// newCloudApp has a folder of photos and a provider that is tested, agreed to and
// chosen. The requests of the set-up are not counted by sent.
func newCloudApp(t *testing.T, photos int) *cloudFixture {
	t.Helper()
	keyring.MockInit()
	f := &cloudFixture{t: t, server: llmtest.New(t), local: &fakeDescriber{onPhoto: func() error { return nil }}}
	a, folder, _, _ := newDescribingApp(t, f.local, photos)
	f.a, f.folder = a, folder
	a.Version = "dev"
	a.work.SetEmitter(func(name string, data ...any) {
		f.mu.Lock()
		defer f.mu.Unlock()
		encoded, _ := json.Marshal(data)
		f.events = append(f.events, name+" "+string(encoded))
		if name == "ai:step-failed" || name == "ai:error" {
			message, _ := data[0].(map[string]interface{})["error"].(string)
			f.failures = append(f.failures, message)
		}
	})
	watchJobs(a)
	modelsOf(a).Register(&failingModel{
		fakeModel: fakeModel{name: "quality", available: true}, category: scoring.CategoryQuality,
		fail: func() error { return nil },
	})
	modelsOf(a).Register(&failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection})
	a.Paths = paths.Layout{Runtime: t.TempDir()}
	require.NoError(t, os.MkdirAll(filepath.Join(a.Paths.Runtime, "models"), 0o700))
	require.NoError(t, a.SetAIScoringEnabled(true))
	a.PathAllowed = func(string) bool { return true }
	a.cloudAI.newProvider = func(e llm.Endpoint) (llm.Provider, error) {
		return providers.New(f.server.Endpoint(e.Profile, e.Key))
	}
	clock := &hurriedClock{now: time.Now()}
	f.clock = clock
	a.cloudAI.newGate = func(workers int) *llm.Gate { return llm.NewGateWithClock(workers, clock) }
	// The addresses of programs on this computer that tests use have nothing behind them.
	a.cloudAI.runsHere = func(context.Context, llm.Endpoint, string) error { return nil }

	f.id = f.addProvider("openai", "gpt-6-luna", testKey)
	require.NoError(t, a.UseAIProvider(f.id))
	f.server.Default(llmtest.Answer(goodAnswer))
	return f
}

func (f *cloudFixture) addProvider(profile, model, key string) string {
	t := f.t
	t.Helper()
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: profile, Model: model})
	require.NoError(t, err)
	require.NoError(t, f.a.SaveAIProviderKey(id, key, false))
	f.server.Script(llmtest.Answer(probeAnswer))
	result, err := f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
	require.NoError(t, f.agree(id))
	return id
}

// agree agrees as a person who read the text now.
func (f *cloudFixture) agree(id string) error {
	f.t.Helper()
	asked, err := f.a.GetAIConsent(id, "")
	require.NoError(f.t, err)
	return f.a.AgreeToAIProvider(id, consentVersion, asked.Host)
}

// sent is how many questions the provider got since the set-up.
func (f *cloudFixture) sent() int {
	n := 0
	for _, r := range f.server.Requests() {
		if r.Method == http.MethodPost {
			n++
		}
	}
	return n - 1 // the connection test
}

func (f *cloudFixture) estimate(scope string) CloudRunEstimate {
	f.t.Helper()
	est, err := f.a.EstimateCloudRun(f.folder, scope, f.shown)
	require.NoError(f.t, err)
	return est
}

func (f *cloudFixture) wait() {
	f.t.Helper()
	require.Eventually(f.t, func() bool { return !f.a.analyzer.Running() }, time.Minute, time.Millisecond)
}

func (f *cloudFixture) run(scope string) jobs.Job {
	f.t.Helper()
	est := f.estimate(scope)
	require.NotEmpty(f.t, est.ID, est.Problem)
	f.mu.Lock()
	f.failures = nil
	f.mu.Unlock()
	require.NoError(f.t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	return lastJob(f.t, f.a, jobAnalysis)
}

func (f *cloudFixture) described() []storage.VLMScoreRow {
	f.t.Helper()
	rows, err := f.a.store.GetVLMScoresForFolder(f.folder)
	require.NoError(f.t, err)
	return rows
}

func (f *cloudFixture) failureCounts() int {
	f.t.Helper()
	scores, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(f.t, err)
	total := 0
	for i := range scores {
		total += scores[i].DescribeFailures
	}
	return total
}

func (f *cloudFixture) usage() []string {
	f.t.Helper()
	month := time.Now().Format("2006-01")
	rows, err := f.a.store.AIUsageRows(month, month)
	require.NoError(f.t, err)
	var runs []string
	for i := range rows {
		if rows[i].Stage != "test" {
			runs = append(runs, rows[i].RunID)
		}
	}
	return runs
}

// samePerson makes the first two photos show one person.
func (f *cloudFixture) samePerson() {
	f.t.Helper()
	require.NoError(f.t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	for _, name := range []string{"1.png", "2.png"} {
		_, err := f.a.store.SaveFaceDetection(actor(f.a.store), &storage.FaceDetection{
			PhotoPath: filepath.Join(f.folder, name), Embedding: embeddingBytes(personVector(0)),
		})
		require.NoError(f.t, err)
	}
	f.a.analysis.ClusterFaces(actor(f.a.store), f.folder)
}

func TestCloudRunDescribesAndRanks(t *testing.T) {
	f := newCloudApp(t, 5)
	f.samePerson()
	// R1: the analysis itself never sends, and leaves descriptions to the run.
	assert.Zero(t, f.sent())
	assert.Zero(t, f.local.requests)
	assert.Empty(t, f.described())

	_, err := f.a.SetVLMCustomInstructions("Look at the light")
	require.NoError(t, err)
	est := f.estimate(scopeMissing)
	assert.Equal(t, 5, est.Photos, est.Problem)
	assert.Equal(t, 1, est.Groups)
	assert.True(t, est.Priced)
	assert.Positive(t, est.ExpectedUSD)
	assert.Greater(t, est.CapUSD, est.ExpectedUSD)
	assert.Equal(t, 5.0, est.LimitUSD)

	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	job := lastJob(t, f.a, jobAnalysis)
	assert.Equal(t, jobs.Done, job.State, job.Message)
	assert.Empty(t, job.Destination)
	assert.Equal(t, 6, f.sent())
	assert.Zero(t, f.local.requests+f.local.ranks, "the engine on this computer stays out")
	rows := f.described()
	require.Len(t, rows, 5)
	assert.Equal(t, "gpt-6-luna", rows[0].ModelName)
	assert.Equal(t, "openai", rows[0].Backend)
	assert.Equal(t, vlm.HashCustomInstructions("Look at the light"), rows[0].CustomInstructionsHash)
	rankings, err := f.a.GetVLMRankingsForFolder(f.folder)
	require.NoError(t, err)
	require.Len(t, rankings, 1)
	assert.Len(t, rankings[0].Rankings, 2)
	assert.NotEmpty(t, f.usage())
	// R5: nothing of the file but its pixels.
	for _, r := range f.server.Requests() {
		assert.NotContains(t, string(r.Body), f.folder)
		assert.NotContains(t, string(r.Body), "1.png")
	}

	providersNow, err := f.a.GetAIProviders()
	require.NoError(t, err)
	require.Len(t, providersNow.Providers, 1)
	info := providersNow.Providers[0]
	assert.Equal(t, f.id, providersNow.Active)
	assert.Equal(t, "set", info.KeyState)
	assert.Equal(t, "fXYZ", info.KeyHint)
	assert.True(t, info.Tested && info.Consented)
	assert.Equal(t, "bundled", info.PriceSource)
	assert.Equal(t, "0.1", info.PriceIn)
	assert.Positive(t, info.SpentTokens)

	again := f.estimate(scopeMissing)
	assert.Empty(t, again.ID)
	assert.Equal(t, "nothing", again.Reason)
	assert.Equal(t, 5, again.Described)

	all := f.run(scopeAll)
	assert.Equal(t, jobs.Done, all.State, all.Message)
	assert.Equal(t, 11, f.sent(), "scored again, the stand-in models find no person to compare")
}

// R1: nothing is sent without a run that was confirmed, as it was confirmed.
func TestCloudRunNeedsItsTicket(t *testing.T) {
	f := newCloudApp(t, 2)
	a := f.a
	start := func(id string) error { return a.StartCloudRun(id, CloudRunOptions{}) }
	assert.ErrorIs(t, start(""), errOldEstimate)
	assert.ErrorIs(t, start("foreign"), errOldEstimate)

	// The set-up's run id is no ticket, and a new estimate replaces the one before.
	require.NoError(t, a.RunAIAnalysis(f.folder))
	f.wait()
	first := f.estimate(scopeMissing)
	second := f.estimate(scopeMissing)
	assert.ErrorIs(t, start(first.ID), errOldEstimate)

	a.cloudAI.ticket.created = time.Now().Add(-ticketLife - time.Second)
	assert.ErrorIs(t, start(second.ID), errOldEstimate)

	changes := map[string]func(){
		"budget": func() {
			limit := 3.0
			_, err := a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6-luna", LimitUSD: &limit})
			require.NoError(t, err)
		},
		"model": func() {
			_, err := a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6.1-terra"})
			require.NoError(t, err)
		},
		"consent": func() { require.NoError(t, a.WithdrawAIConsent(f.id)) },
	}
	for _, name := range []string{"budget", "model", "consent"} {
		est := f.estimate(scopeMissing)
		require.NotEmpty(t, est.ID, "%s: %s", name, est.Problem)
		changes[name]()
		assert.Error(t, start(est.ID), name)
		if name == "model" {
			assert.Equal(t, "test", f.estimate(scopeMissing).Reason)
			_, err := a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6-luna"})
			require.NoError(t, err)
			f.server.Script(llmtest.Answer(probeAnswer))
			_, err = a.TestAIProvider(f.id)
			require.NoError(t, err)
		}
	}
	assert.Equal(t, localAIProvider, a.config().AIProvider)
	assert.Equal(t, "noProvider", f.estimate(scopeMissing).Reason)
	assert.ErrorIs(t, a.UseAIProvider(f.id), errNotReadyProvider)
	assert.Equal(t, 1, f.sent(), "only the second test")

	// A stale copy of the settings can't choose a provider.
	cfg := *a.config()
	cfg.AIProvider = f.id
	require.NoError(t, a.SaveAppConfig(cfg))
	assert.Equal(t, localAIProvider, a.config().AIProvider)
}

func TestCloudRunCaps(t *testing.T) {
	f := newCloudApp(t, 3)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	for _, bad := range []float64{math.NaN(), math.Inf(1), -1, 1e-9, 100} {
		est := f.estimate(scopeMissing)
		require.NotEmpty(t, est.ID)
		assert.Error(t, f.a.StartCloudRun(est.ID, CloudRunOptions{CapUSD: bad}), "cap %v", bad)
	}
	assert.Zero(t, f.sent())

	// A budget lowered during a run stops the next request.
	var once sync.Once
	limit := 0.01
	f.server.Default(llmtest.Delay(50*time.Millisecond, llmtest.Complete(llmtest.Completion{
		Text: goodAnswer, PromptTokens: 200_000, CompletionTokens: 10,
	})))
	est := f.estimate(scopeMissing)
	f.a.cloudAI.newGate = func(int) *llm.Gate { return llm.NewGate(1) }
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() >= 1 }, time.Minute, time.Millisecond)
	once.Do(func() {
		_, err := f.a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6-luna", LimitUSD: &limit})
		require.NoError(t, err)
	})
	f.wait()
	job := lastJob(t, f.a, jobAnalysis)
	assert.Equal(t, jobs.Partial, job.State)
	assert.Contains(t, job.Message, "budget is reached")
	assert.Less(t, f.sent(), 3)
	assert.Zero(t, f.failureCounts())
	assert.Equal(t, "budget", f.estimate(scopeMissing).Reason)
}

// R7: a provider's failure ends or thins a run, and marks no photo as
// undescribable unless the photo was the trouble.
func TestCloudRunProviderFailures(t *testing.T) {
	tests := []struct {
		name     string
		step     llmtest.Step
		message  string
		min, max int // requests
		failures int
	}{
		{"key refused", llmtest.Error(401, "invalid_api_key", ""), "refused the key", 1, 4, 0},
		{"no credit", llmtest.Error(402, "", ""), "no credit", 1, 4, 0},
		{"model gone", llmtest.Error(404, "model_not_found", ""), "no longer offers", 1, 4, 0},
		{"long wait", llmtest.RetryAfter(2400), "asks to wait 40 minutes", 1, 4, 0},
		{"server errors", llmtest.Error(500, "server_error", ""), "is not answering", 4, 40, 0},
		{"rate limits", llmtest.RetryAfter(-1), "not accepting", 4, 200, 0},
		{"bad requests", llmtest.Error(400, "invalid_value", ""), "no longer accepts", 3, 6, 0},
		{"a dialect field", llmtest.Error(400, "unsupported", "reasoning_effort"), "no longer accepts", 1, 4, 0},
		{"redirect", llmtest.Redirect("https://elsewhere.invalid/"), "elsewhere", 1, 4, 0},
		{"too large", llmtest.Error(413, "too_large", ""), "could not describe 10 of 10", 10, 10, 10},
		{"refusals", llmtest.Complete(llmtest.Completion{Refusal: "no"}), "could not describe 10 of 10", 10, 10, 10},
		{"unreadable", llmtest.Answer("not an answer"), "can't use", 5, 16, -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newCloudApp(t, 10)
			require.NoError(t, f.a.RunAIAnalysis(f.folder))
			f.wait()
			f.server.Default(tc.step)
			job := f.run(scopeMissing)
			assert.Equal(t, jobs.Partial, job.State)
			assert.Contains(t, job.Message, tc.message)
			assert.GreaterOrEqual(t, f.sent(), tc.min)
			assert.LessOrEqual(t, f.sent(), tc.max)
			if tc.failures >= 0 {
				assert.Equal(t, tc.failures, f.failureCounts())
			} else {
				assert.Less(t, f.failureCounts(), 10)
			}
			assert.Empty(t, f.described())
			assert.NotContains(t, job.Message, testKey)
		})
	}
}

// R6: a description that was paid for stays until a new one is there.
func TestCloudRunAllKeepsDescriptions(t *testing.T) {
	f := newCloudApp(t, 3)
	f.samePerson()
	require.Equal(t, jobs.Done, f.run(scopeMissing).State)
	before := f.described()
	require.Len(t, before, 3)

	f.server.Default(llmtest.Error(401, "invalid_api_key", ""))
	est := f.estimate(scopeAll)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{ForgetPeople: true}))
	f.wait()
	assert.Equal(t, jobs.Partial, lastJob(t, f.a, jobAnalysis).State)
	// The descriptions stay, each still marked as asked to be made again, so that
	// the next run counts them.
	after := f.described()
	for i := range after {
		assert.Equal(t, storage.PromptToReplace, after[i].PromptVersion)
		after[i].PromptVersion = before[i].PromptVersion
	}
	assert.Equal(t, before, after)
	assert.Equal(t, 3, f.estimate(scopeMissing).MissingPhotos)
	scores, err := f.a.store.GetAIScoresForFolder(f.folder)
	require.NoError(t, err)
	for i := range scores {
		assert.NotEmpty(t, scores[i].Provider, "scored again")
	}
}

func TestCloudRunPauseContinueStop(t *testing.T) {
	f := newCloudApp(t, 12)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Delay(30*time.Millisecond, llmtest.Answer(goodAnswer)))
	pause := func() {
		list := f.a.GetJobs()
		f.a.PauseJob(list[len(list)-1].ID)
		f.wait()
		assert.Equal(t, jobs.Paused, lastJob(t, f.a, jobAnalysis).State)
	}
	reach := func(n int) {
		require.Eventually(t, func() bool { return len(f.described()) >= n }, time.Minute, time.Millisecond)
	}

	est := f.estimate(scopeMissing)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	reach(1)
	pause()
	// What was out finished and counts at its price. A cut-off request would
	// count at its worst case, and two pauses could then use up the run.
	noHolds := func() {
		month := time.Now().Format("2006-01")
		rows, err := f.a.store.AIUsageRows(month, month)
		require.NoError(t, err)
		for i := range rows {
			assert.Zero(t, rows[i].ReservedCost, "the pause left a hold behind")
		}
	}
	noHolds()
	for i := range 2 {
		state, err := f.a.PausedCloudRun(f.folder)
		require.NoError(t, err)
		require.True(t, state.CanContinue, state.Reason)
		assert.Positive(t, state.LeftUSD)
		assert.Less(t, state.LeftUSD, est.CapUSD)
		assert.Equal(t, 12-len(f.described()), state.Photos)
		require.NoError(t, f.a.ContinueCloudRun(f.folder))
		if i == 0 {
			reach(len(f.described()) + 1)
			pause()
			noHolds()
		}
	}
	f.wait()
	assert.Len(t, f.described(), 12)
	runs := f.usage()
	require.Len(t, runs, 1, "the parts of a run count in one row")
	assert.Equal(t, est.ID, runs[0])
	assert.ErrorIs(t, f.a.ContinueCloudRun(f.folder), errNothingToGo)

	// Stop drops the run, and a changed photo refuses it.
	start := func() {
		require.NoError(t, f.a.store.ClearAllVLMData(actor(f.a.store)))
		est = f.estimate(scopeMissing)
		require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
		reach(1)
	}
	start()
	list := f.a.GetJobs()
	f.a.StopJob(list[len(list)-1].ID)
	f.wait()
	assert.ErrorIs(t, f.a.ContinueCloudRun(f.folder), errNothingToGo)

	start()
	pause()
	for _, shot := range f.a.pausedTicket(f.folder).remaining() {
		require.NoError(t, os.Chtimes(shot.path, time.Now(), time.Now().Add(time.Hour)))
		break
	}
	sent := f.sent()
	state, err := f.a.PausedCloudRun(f.folder)
	require.NoError(t, err)
	assert.False(t, state.CanContinue)
	assert.Error(t, f.a.ContinueCloudRun(f.folder))
	assert.Equal(t, sent, f.sent())

	// After a restart there is nothing to continue.
	start()
	pause()
	restarted := NewApp(f.a.store)
	assert.ErrorIs(t, restarted.ContinueCloudRun(f.folder), errNothingToGo)
}

func TestCloudRunShutdown(t *testing.T) {
	f := newCloudApp(t, 6)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Silence())
	est := f.estimate(scopeMissing)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() == 4 }, time.Minute, time.Millisecond)
	require.Eventually(t, func() bool {
		list := f.a.GetJobs()
		return list[len(list)-1].Destination == "OpenAI"
	}, time.Minute, time.Millisecond)

	within(t, 2*time.Second, "shutdown", f.a.Shutdown)
	assert.False(t, f.a.analyzer.Running())
	month := time.Now().Format("2006-01")
	rows, err := f.a.store.AIUsageRows(month, month)
	require.NoError(t, err)
	var held int64
	for i := range rows {
		if rows[i].Stage == stageDescribeName {
			held += rows[i].ReservedTokens
		}
	}
	assert.Positive(t, held, "what may have been billed counts in full")
}

const stageDescribeName = "describe"

// R2: the key is nowhere but in the keychain.
func TestCloudKeyNeverLeaves(t *testing.T) {
	var log syncBuffer
	previous := logger.Log
	logger.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { logger.Log = previous })

	f := newCloudApp(t, 3)
	f.samePerson()
	var results []any
	keep := func(values ...any) { results = append(results, values...) }
	for _, step := range []llmtest.Step{
		llmtest.KeyEverywhere(401), llmtest.KeyEverywhere(400), llmtest.KeyEverywhere(429), llmtest.KeyEverywhere(500),
		llmtest.ErrorInside(), llmtest.InvalidJSON(), llmtest.Drop(), llmtest.Error(400, testKey, testKey),
	} {
		f.server.Default(step)
		job := f.run(scopeAll)
		result, err := f.a.TestAIProvider(f.id)
		keep(job, result, err)
		f.server.Script(llmtest.Answer(probeAnswer))
		_, err = f.a.TestAIProvider(f.id)
		keep(err)
	}
	f.server.ScriptModels(llmtest.KeyEverywhere(500))
	models, err := f.a.ListAIModels(f.id)
	keep(models, err)
	infos, err := f.a.GetAIProviders()
	keep(infos, err)
	keyring.MockInitWithError(fmt.Errorf("no keychain"))
	keep(f.a.SaveAIProviderKey(f.id, testKey, false), f.a.SaveAIProviderKey(f.id, testKey+" x", false))

	forbidden := []string{testKey, base64.StdEncoding.EncodeToString([]byte(testKey)), "UNIQUEMARKER"}
	search := func(where, text string) {
		for _, s := range forbidden {
			assert.NotContains(t, text, s, where)
		}
	}
	search("log", log.String())
	f.mu.Lock()
	search("events", strings.Join(f.events, "\n"))
	f.mu.Unlock()
	search("results", fmt.Sprintf("%+v %#v", results, results))
	encoded, err := json.Marshal(results)
	require.NoError(t, err)
	search("results as JSON", string(encoded))
	rows, err := f.a.store.ListAIProviders()
	require.NoError(t, err)
	search("database rows", fmt.Sprintf("%+v", rows))
	for _, root := range []string{f.folder, f.a.Paths.Runtime, f.a.thumbCache.CacheDir()} {
		require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				data, readErr := os.ReadFile(path)
				require.NoError(t, readErr)
				search(path, string(data))
			}
			return err
		}))
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// R3: a key only goes to the address it was entered for.
func TestCloudKeyStaysWithItsAddress(t *testing.T) {
	f := newCloudApp(t, 1)
	other := llmtest.New(t)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Redirect(other.URL + "/chat/completions"))
	f.run(scopeMissing)
	assert.Zero(t, other.Count())

	f.a.cloudAI.newProvider = nil
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "https://one.invalid/v1", Model: "m"})
	require.NoError(t, err)
	require.NoError(t, f.a.SaveAIProviderKey(id, testKey, false))
	row, err := f.a.store.GetAIProvider(id)
	require.NoError(t, err)
	move := AIProviderInput{ID: id, Profile: "custom", Name: "Mine", BaseURL: "https://two.invalid/v1", Model: "m"}

	// The old key can't be deleted: the address stays.
	keyring.MockInitWithError(fmt.Errorf("locked"))
	_, err = f.a.SaveAIProvider(move)
	assert.ErrorIs(t, err, errKeyNotDeleted)
	assert.ErrorIs(t, f.a.RemoveAIProvider(id), errKeyNotDeleted)
	kept, err := f.a.store.GetAIProvider(id)
	require.NoError(t, err)
	assert.Equal(t, row.BaseURL, kept.BaseURL)

	keyring.MockInit()
	_, err = f.a.SaveAIProvider(move)
	require.NoError(t, err)
	moved, err := f.a.store.GetAIProvider(id)
	require.NoError(t, err)
	assert.Empty(t, moved.KeyHint+moved.Consent+moved.Probe)
	state, hint := f.a.keyState(t.Context(), &moved, false)
	assert.Equal(t, "none", state+hint)

	// Without a keychain, a key until quit does not block anything.
	keyring.MockInitWithError(fmt.Errorf("no keychain"))
	assert.ErrorIs(t, f.a.SaveAIProviderKey(id, testKey, false), errNoKeychain)
	require.NoError(t, f.a.SaveAIProviderKey(id, testKey, true))
	moved, err = f.a.store.GetAIProvider(id)
	require.NoError(t, err)
	state, _ = f.a.keyState(t.Context(), &moved, false)
	assert.Equal(t, "session", state)
	move.BaseURL = "https://three.invalid/v1"
	_, err = f.a.SaveAIProvider(move)
	require.NoError(t, err)
	require.NoError(t, f.a.SaveAIProviderKey(id, testKey, true))
	require.NoError(t, f.a.RemoveAIProvider(id))
}

// A RAW and its JPEG are paid for once, and rejected photos are never sent.
func TestCloudRunShotsAndRejects(t *testing.T) {
	f := newCloudApp(t, 3)
	raw := filepath.Join(f.folder, "1.cr3")
	require.NoError(t, os.Remove(filepath.Join(f.folder, "1.png")))
	jpg := filepath.Join(f.folder, "1.jpg")
	require.NoError(t, imaging.Save(stdimage.NewGray(stdimage.Rect(0, 0, 40, 30)), jpg))
	require.NoError(t, os.WriteFile(raw, []byte("not a picture"), 0o600))
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	require.NoError(t, f.a.store.SetFlags(actor(f.a.store), []string{filepath.Join(f.folder, "2.png")}, "s", storage.FlagReject))

	est := f.estimate(scopeMissing)
	assert.Equal(t, 2, est.Photos)
	assert.Equal(t, 1, est.Rejected)
	assert.Equal(t, 0, f.estimate(scopePicked).Photos)
	f.run(scopeMissing)
	assert.Equal(t, 2, f.sent())
	var paths []string
	for _, row := range f.described() {
		paths = append(paths, row.PhotoPath)
	}
	assert.ElementsMatch(t, []string{jpg, raw, filepath.Join(f.folder, "3.png")}, paths)

	// One file of a shot lacks it: it is copied, and nothing is sent.
	require.NoError(t, f.a.store.DeleteVLMDataForPhoto(actor(f.a.store), raw, trace.WhyAsked))
	assert.Equal(t, 0, f.estimate(scopeMissing).Photos)
}

// Paths from the window are only read in folders that are open.
func TestCloudRunPathsMustBeOpen(t *testing.T) {
	f := newCloudApp(t, 1)
	photo := filepath.Join(f.folder, "1.png")
	consent, err := f.a.GetAIConsent(f.id, photo)
	require.NoError(t, err)
	require.NotNil(t, consent.Sample)
	assert.True(t, strings.HasPrefix(consent.Sample.Src, "data:image/jpeg;base64,"))
	f.a.PathAllowed = func(string) bool { return false }
	_, err = f.a.GetAIConsent(f.id, photo)
	assert.Error(t, err)
	_, err = f.a.EstimateCloudRun(f.folder, scopeMissing, nil)
	assert.Error(t, err)
}

func TestCloudWithdrawStopsTheRun(t *testing.T) {
	f := newCloudApp(t, 6)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Silence())
	est := f.estimate(scopeMissing)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() == 4 }, time.Minute, time.Millisecond)
	require.NoError(t, f.a.WithdrawAIConsent(f.id))
	f.wait()
	assert.Equal(t, jobs.Cancelled, lastJob(t, f.a, jobAnalysis).State)
	assert.Equal(t, 4, f.sent())
	assert.ErrorIs(t, f.a.ContinueCloudRun(f.folder), errNothingToGo)
}

func TestCancelAITest(t *testing.T) {
	f := newCloudApp(t, 1)
	f.server.Script(llmtest.Silence())
	done := make(chan error, 1)
	go func() {
		_, err := f.a.TestAIProvider(f.id)
		done <- err
	}()
	require.Eventually(t, func() bool { return f.sent() == 1 }, time.Minute, time.Millisecond)
	require.NoError(t, f.a.CancelAITest())
	select {
	case err := <-done:
		assert.ErrorContains(t, err, "cancelled")
	case <-time.After(5 * time.Second):
		t.Fatal("the test goes on")
	}
	_, err := f.a.ListAIModels(f.id)
	require.NoError(t, err)
}

// A model without a known price, and one on this computer, are bounded by tokens.
func TestCloudRunWithoutPrice(t *testing.T) {
	f := newCloudApp(t, 2)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	for _, address := range []string{"https://models.invalid/v1", "http://localhost:11434/v1"} {
		id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: address, Model: "m"})
		require.NoError(t, err)
		f.server.Script(llmtest.Answer(probeAnswer))
		result, err := f.a.TestAIProvider(id)
		require.NoError(t, err)
		require.True(t, result.Works, result.Problem)
		require.NoError(t, f.agree(id))
		require.NoError(t, f.a.UseAIProvider(id))
		require.NoError(t, f.a.store.ClearAllVLMData(actor(f.a.store)))

		est := f.estimate(scopeMissing)
		require.NotEmpty(t, est.ID, est.Problem)
		assert.False(t, est.Priced)
		assert.Zero(t, est.CapUSD)
		assert.Equal(t, strings.HasPrefix(address, "http:"), est.Local)
		if est.Local {
			assert.Zero(t, est.CapTokens)
		} else {
			assert.Positive(t, est.CapTokens)
		}
		assert.Error(t, f.a.StartCloudRun(est.ID, CloudRunOptions{CapTokens: 10}))
		assert.Equal(t, jobs.Done, f.run(scopeMissing).State)
		assert.Len(t, f.described(), 2)
	}
}

// A turned photo that was read upright keeps saying so, or scoring it again would
// drop its description.
func TestOutdatedScoresKeepTheUprightMark(t *testing.T) {
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	folder := t.TempDir()
	turned, plain := filepath.Join(folder, "a.cr3"), filepath.Join(folder, "b.jpg")
	require.NoError(t, store.SaveAIScore(actor(store), &storage.AIScore{PhotoPath: turned, Provider: "local:detector" + analysis.UprightMark}))
	require.NoError(t, store.SaveAIScore(actor(store), &storage.AIScore{PhotoPath: plain, Provider: "local:detector"}))
	require.NoError(t, store.MarkAIScoresOutdated(folder))
	score, err := store.GetAIScore(turned)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(score.Provider, analysis.UprightMark))
	assert.NotContains(t, score.Provider, "detector")
	score, err = store.GetAIScore(plain)
	require.NoError(t, err)
	assert.Empty(t, score.Provider)
}

// The agreement is to the address the person read.
func TestCloudConsentNamesTheHost(t *testing.T) {
	f := newCloudApp(t, 1)
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "https://models.invalid/v1", Model: "m"})
	require.NoError(t, err)
	asked, err := f.a.GetAIConsent(id, "")
	require.NoError(t, err)
	_, err = f.a.SaveAIProvider(AIProviderInput{ID: id, Profile: "custom", Name: "Mine", BaseURL: "https://other.invalid/v1", Model: "m"})
	require.NoError(t, err)
	assert.Error(t, f.a.AgreeToAIProvider(id, consentVersion, asked.Host))
	assert.Error(t, f.a.AgreeToAIProvider(id, consentVersion, ""))
	p, err := f.a.store.GetAIProvider(id)
	require.NoError(t, err)
	assert.False(t, consented(&p))
	require.NoError(t, f.a.AgreeToAIProvider(id, consentVersion, "other.invalid"))
}

// A server on this computer that reports no use keeps every hold in full, and no
// cap that the person didn't set ends the run for it.
func TestCloudRunLocalWithoutUsage(t *testing.T) {
	f := newCloudApp(t, 40)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "http://localhost:11434/v1", Model: "m"})
	require.NoError(t, err)
	f.server.Script(llmtest.Answer(probeAnswer))
	_, err = f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.NoError(t, f.agree(id))
	require.NoError(t, f.a.UseAIProvider(id))
	f.server.Default(llmtest.Complete(llmtest.Completion{Text: goodAnswer, NoUsage: true}))

	est := f.estimate(scopeMissing)
	require.NotEmpty(t, est.ID, est.Problem)
	assert.Zero(t, est.CapTokens)
	job := f.run(scopeMissing)
	assert.Equal(t, jobs.Done, job.State, job.Message)
	assert.Len(t, f.described(), 40)
}

// A ranking of the picked few would count as that of all of a person's photos.
func TestCloudRunPickedComparesWholePeople(t *testing.T) {
	f := newCloudApp(t, 3)
	f.samePerson()
	third := filepath.Join(f.folder, "3.png")
	_, err := f.a.store.SaveFaceDetection(actor(f.a.store), &storage.FaceDetection{PhotoPath: third, Embedding: embeddingBytes(personVector(0))})
	require.NoError(t, err)
	f.a.analysis.ClusterFaces(actor(f.a.store), f.folder)
	require.NoError(t, f.a.store.SetFlags(actor(f.a.store),
		[]string{filepath.Join(f.folder, "1.png"), filepath.Join(f.folder, "2.png")}, "s", storage.FlagPick))
	rankings := func() int {
		found, err := f.a.GetVLMRankingsForFolder(f.folder)
		require.NoError(t, err)
		return len(found)
	}

	// Left out by a reject at the estimate, and back before the start: the run
	// does not hold that photo, so the person is not compared.
	require.NoError(t, f.a.store.SetFlags(actor(f.a.store), []string{third}, "s", storage.FlagReject))
	est := f.estimate(scopePicked)
	assert.Equal(t, 1, est.Groups)
	require.NoError(t, f.a.store.SetFlags(actor(f.a.store), []string{third}, "s", storage.FlagNone))
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	assert.Equal(t, 2, f.sent())
	assert.Zero(t, rankings())

	est = f.estimate(scopePicked)
	assert.Zero(t, est.Groups)
	assert.Equal(t, "nothing", est.Reason)

	require.Equal(t, 1, f.estimate(scopeMissing).Groups)
	assert.Equal(t, jobs.Done, f.run(scopeMissing).State)
	assert.Equal(t, 1, rankings())
}

// A refused cap leaves the estimate, which still starts one run only.
func TestCloudRunRefusedCapKeepsTheTicket(t *testing.T) {
	f := newCloudApp(t, 2)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	est := f.estimate(scopeMissing)
	for _, bad := range []CloudRunOptions{{CapUSD: 1e-9}, {CapUSD: 100}, {CapTokens: 1}} {
		assert.Error(t, f.a.StartCloudRun(est.ID, bad), "%+v", bad)
	}
	assert.Zero(t, f.sent())

	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- f.a.StartCloudRun(est.ID, CloudRunOptions{}) }()
	}
	first, second := <-errs, <-errs
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	assert.ErrorIs(t, second, errOldEstimate)
	f.wait()
	assert.Equal(t, 2, f.sent())
	assert.Len(t, f.described(), 2)
}

// A photo that arrives after the estimate is not sent, so its person is not
// compared until a run holds all their photos.
func TestCloudRunPhotoAddedAfterTheEstimate(t *testing.T) {
	f := newCloudApp(t, 2)
	f.samePerson()
	rankings := func() int {
		found, err := f.a.GetVLMRankingsForFolder(f.folder)
		require.NoError(t, err)
		return len(found)
	}
	est := f.estimate(scopeMissing)
	assert.Equal(t, 1, est.Groups)

	third := filepath.Join(f.folder, "3.png")
	data, err := os.ReadFile(filepath.Join(f.folder, "1.png"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(third, data, 0o600))
	// Analyzed here already, so that the run keeps the face given to it below.
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	_, err = f.a.store.SaveFaceDetection(actor(f.a.store), &storage.FaceDetection{PhotoPath: third, Embedding: embeddingBytes(personVector(0))})
	require.NoError(t, err)
	f.a.analysis.ClusterFaces(actor(f.a.store), f.folder)

	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	assert.Zero(t, rankings())

	assert.Equal(t, jobs.Done, f.run(scopeMissing).State)
	assert.Equal(t, 1, rankings())
}

// Nothing is cleared under a run that is paying for what it makes.
func TestClearingIsRefusedDuringAPaidRun(t *testing.T) {
	f := newCloudApp(t, 3)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Delay(100*time.Millisecond, llmtest.Answer(goodAnswer)))
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
	require.Eventually(t, f.a.paidRunGoing, time.Minute, time.Millisecond)

	var shown userError
	for name, clearData := range map[string]func() error{
		"ClearAIData":     func() error { return f.a.ClearAIData(f.folder, false) },
		"ClearVLMData":    func() error { return f.a.ClearVLMData(f.folder) },
		"ClearAllVLMData": f.a.ClearAllVLMData,
	} {
		assert.ErrorAs(t, clearData(), &shown, name)
	}
	f.wait()
	assert.Len(t, f.described(), 3)

	// "Clear AI data" in Settings is the person's wish, with a provider chosen too.
	assert.Equal(t, 3, f.a.GetAIStorageInfo().PaidDescriptions)
	require.NoError(t, f.a.ClearAllVLMData())
	assert.Empty(t, f.described())
	assert.NotEmpty(t, f.usage(), "what was spent stays counted")
}

// "Analyze again" never throws paid descriptions away: without a local engine
// they all stay, and with one each is replaced by its successor.
func TestAnalyzeAgainKeepsPaidDescriptions(t *testing.T) {
	for name, forgetPeople := range map[string]bool{"people kept": false, "people forgotten": true} {
		t.Run(name, func(t *testing.T) {
			f := newCloudApp(t, 2)
			f.samePerson()
			require.Equal(t, jobs.Done, f.run(scopeMissing).State)
			paid := f.described()
			require.Len(t, paid, 2)
			require.NoError(t, f.a.UseAIProvider(localAIProvider))
			f.a.engine.Use(f.a.engine.Manager(), vlm.HardwareProfile{Tier: vlm.TierBasic}) // a computer that can run the engine
			engine := f.a.engine.Manager()
			again := func() {
				require.NoError(t, f.a.ClearAIData(f.folder, forgetPeople))
				require.NoError(t, f.a.RunAIAnalysis(f.folder))
				f.wait()
			}

			require.NoError(t, f.a.ClearAIData(f.folder, forgetPeople))
			rankings, err := f.a.store.GetVLMRankingsForFolder(f.folder)
			require.NoError(t, err)
			assert.Len(t, rankings, 1)

			f.a.engine.Use(vlm.NewManager(vlm.DefaultManagerConfig(), nil), vlm.HardwareProfile{Tier: f.a.engine.Tier()})
			again()
			kept := f.described()
			require.Len(t, kept, 2)
			for i := range kept {
				assert.Equal(t, paid[i].Backend, kept[i].Backend)
				assert.Equal(t, paid[i].Explanation, kept[i].Explanation)
			}

			f.a.engine.Use(engine, vlm.HardwareProfile{Tier: f.a.engine.Tier()})
			again()
			replaced := f.described()
			require.Len(t, replaced, 2)
			for i := range replaced {
				assert.NotEqual(t, paid[i].Backend, replaced[i].Backend)
			}
		})
	}
}

// The window says at the end of a paid run what it used and why it stopped.
func TestPaidRunReportsItsUse(t *testing.T) {
	f := newCloudApp(t, 3)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	completed := func() analysis.AICompleteEvent {
		f.mu.Lock()
		defer f.mu.Unlock()
		for i := len(f.events) - 1; i >= 0; i-- {
			if payload, ok := strings.CutPrefix(f.events[i], "ai:complete "); ok {
				var got []analysis.AICompleteEvent
				require.NoError(t, json.Unmarshal([]byte(payload), &got))
				return got[0]
			}
		}
		t.Fatal("no ai:complete event")
		return analysis.AICompleteEvent{}
	}
	assert.Nil(t, completed().Paid, "nothing was sent")

	est := f.estimate(scopeMissing)
	assert.Equal(t, [3]int{3, 0, 3}, [3]int{est.MissingPhotos, est.PickedPhotos, est.AllPhotos})
	assert.Equal(t, f.id, est.ProviderID)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	paid := completed().Paid
	require.NotNil(t, paid)
	assert.True(t, paid.Priced)
	assert.Positive(t, paid.SpentUSD)
	assert.Positive(t, paid.SpentTokens)
	assert.Empty(t, paid.Limit)
	assert.Zero(t, paid.Left)

	// The answer takes all of a small budget, so the run stops there.
	limit := 0.01
	f.server.Default(llmtest.Delay(50*time.Millisecond, llmtest.Complete(llmtest.Completion{
		Text: goodAnswer, PromptTokens: 200_000, CompletionTokens: 10,
	})))
	f.a.cloudAI.newGate = func(int) *llm.Gate { return llm.NewGate(1) }
	est = f.estimate(scopeAll)
	before := f.sent()
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() > before }, time.Minute, time.Millisecond)
	_, err := f.a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6-luna", LimitUSD: &limit})
	require.NoError(t, err)
	f.wait()
	paid = completed().Paid
	require.NotNil(t, paid)
	assert.Equal(t, "month", paid.Limit)
	assert.Positive(t, paid.Left)
}

// A release offers only profiles that passed with a real key, and a custom one.
func TestReleaseOffersOnlyTestedProfiles(t *testing.T) {
	f := newCloudApp(t, 1)
	f.a.Version = "v3.0.0"
	got, err := f.a.GetAIProviders()
	require.NoError(t, err)
	for _, p := range got.Profiles {
		profile, ok := llm.ProfileByID(p.ID)
		require.True(t, ok)
		assert.True(t, profile.Tested != "" || p.ID == llm.ProfileCustom, p.ID)
	}
	assert.NotEmpty(t, got.Profiles)
}

// The window puts a failed test at the part that has to be changed.
func TestFailedTestNamesThePartToChange(t *testing.T) {
	f := newCloudApp(t, 1)
	for status, want := range map[int]string{401: "key", 402: "key", 404: "model", 500: ""} {
		f.server.Default(llmtest.Error(status, "", ""))
		result, err := f.a.TestAIProvider(f.id)
		require.NoError(t, err)
		assert.False(t, result.Works)
		assert.Equal(t, want, result.Kind, "status %d", status)
	}
}

// A run stopped while describing everything again keeps what it did not replace
// to be described, so that nothing is paid for twice.
func TestAStoppedRunFromScratchCanBeFinished(t *testing.T) {
	f := newCloudApp(t, 6)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
	f.wait()
	require.Len(t, f.described(), 6)

	// Other instructions tell the new descriptions from the old ones.
	_, err := f.a.SetVLMCustomInstructions("Look at the light")
	require.NoError(t, err)
	before := f.sent()
	f.server.Default(llmtest.Delay(30*time.Millisecond, llmtest.Answer(goodAnswer)))
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeAll).ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() > before+1 }, time.Minute, time.Millisecond)
	list := f.a.GetJobs()
	f.a.StopJob(list[len(list)-1].ID)
	f.wait()

	replaced := len(column(t, f.a, `SELECT photo_path FROM vlm_scores WHERE custom_instructions_hash <> ''`))
	require.Less(t, replaced, 6, "the run was done before it could be stopped")
	est := f.estimate(scopeMissing)
	assert.Equal(t, 6-replaced, est.Photos, est.Problem)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()
	assert.Empty(t, column(t, f.a, `SELECT photo_path FROM vlm_scores WHERE prompt_version = -1`))
	assert.Zero(t, f.estimate(scopeMissing).Photos)
}

// While a run waits for a provider that does not answer, its job still says that
// the provider is where the photos go.
func TestAWaitingRunStillNamesTheProvider(t *testing.T) {
	f := newCloudApp(t, 6)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	f.server.Default(llmtest.Error(503, "overloaded", ""))
	// One request at a time, so that a wait has nothing else under way.
	f.a.cloudAI.newGate = func(int) *llm.Gate { return llm.NewGateWithClock(1, f.clock) }
	var mu sync.Mutex
	var named []string
	f.clock.mu.Lock()
	f.clock.onWait = func() {
		if f.sent() == 0 {
			return
		}
		list := f.a.GetJobs()
		mu.Lock()
		defer mu.Unlock()
		named = append(named, list[len(list)-1].Destination)
	}
	f.clock.mu.Unlock()

	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
	f.wait()

	mu.Lock()
	defer mu.Unlock()
	require.NotEmpty(t, named, "the run never waited")
	for _, name := range named {
		assert.Equal(t, "OpenAI", name)
	}
	assert.Empty(t, lastJob(t, f.a, jobAnalysis).Destination)
}

// A comparison that the provider does not answer usably keeps the ranking there
// was, and is not paid for again by later runs.
func TestAKeptRankingIsNotPaidForAgain(t *testing.T) {
	f := newCloudApp(t, 3)
	f.samePerson()
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
	f.wait()
	rankings, err := f.a.GetVLMRankingsForFolder(f.folder)
	require.NoError(t, err)
	require.Len(t, rankings, 1)

	// Without the models of this computer the people of the folder stay.
	useModels(f.a, scoring.NewRegistry())
	_, err = f.a.SetVLMCustomInstructions("Look at the light")
	require.NoError(t, err)
	f.server.Script(llmtest.Answer(goodAnswer), llmtest.Answer(goodAnswer), llmtest.Answer(goodAnswer))
	f.server.Default(llmtest.Answer("no idea"))
	before := f.sent()
	job := f.run(scopeAll)
	require.Equal(t, jobs.Partial, job.State, job.Message)
	require.Greater(t, f.sent(), before+3, "the comparison was never asked for")

	kept, err := f.a.GetVLMRankingsForFolder(f.folder)
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Len(t, kept[0].Rankings, 2)
	assert.Empty(t, column(t, f.a, `SELECT group_label FROM vlm_ranking_groups WHERE prompt_version = -1`))
	assert.Empty(t, column(t, f.a, `SELECT photo_path FROM vlm_rankings WHERE prompt_version = -1`))
	est := f.estimate(scopeMissing)
	assert.Zero(t, est.Groups)
	assert.Equal(t, "nothing", est.Reason)
}

// A photo that failed before is still to be described when a run that described
// everything again was stopped before reaching it.
func TestAStoppedRunFromScratchForgetsEarlierFailures(t *testing.T) {
	f := newCloudApp(t, 6)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	useModels(f.a, scoring.NewRegistry())
	var files []string
	for i := 1; i <= 6; i++ {
		files = append(files, filepath.Join(f.folder, fmt.Sprintf("%d.png", i)))
	}
	for range 3 {
		require.NoError(t, f.a.store.AddDescribeFailures(files))
	}
	require.Equal(t, 18, f.failureCounts())

	f.server.Default(llmtest.Delay(30*time.Millisecond, llmtest.Answer(goodAnswer)))
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeAll).ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() > 1 }, time.Minute, time.Millisecond)
	list := f.a.GetJobs()
	f.a.StopJob(list[len(list)-1].ID)
	f.wait()

	require.Less(t, len(f.described()), 6, "the run was done before it could be stopped")
	assert.Equal(t, 6-len(f.described()), f.estimate(scopeMissing).Photos)
}

// A program on the person's computer costs nothing: its use has no budget, and
// what a paused run used is listed once, not on both of its parts.
func TestAProgramOfOnesOwnIsFreeAndAContinuedRunIsCountedOnce(t *testing.T) {
	f := newCloudApp(t, 12)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "http://localhost:1234/v1", Model: "m"})
	require.NoError(t, err)
	f.server.Script(llmtest.Answer(probeAnswer))
	_, err = f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.NoError(t, f.agree(id))
	require.NoError(t, f.a.UseAIProvider(id))
	f.server.ScriptModels(llmtest.Models(`{"id":"text-embedding-nomic-embed-text-v1.5"}`, `{"id":"gemma-4-e2b-it"}`))
	models, err := f.a.ListAIModels(id)
	require.NoError(t, err)
	sees := map[string]string{}
	for _, m := range models {
		sees[m.ID] = m.Pictures
	}
	assert.Equal(t, llm.TriNo.String(), sees["text-embedding-nomic-embed-text-v1.5"])
	assert.NotEqual(t, llm.TriNo.String(), sees["gemma-4-e2b-it"])

	f.server.Default(llmtest.Delay(30*time.Millisecond, llmtest.Answer(goodAnswer)))
	before := f.sent()
	require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
	require.Eventually(t, func() bool { return f.sent() > before+1 }, time.Minute, time.Millisecond)
	list := f.a.GetJobs()
	f.a.PauseJob(list[len(list)-1].ID)
	f.wait()
	require.NoError(t, f.a.ContinueCloudRun(f.folder))
	f.wait()

	usage, err := f.a.GetAIUsage("")
	require.NoError(t, err)
	var line *AIUsageLine
	for i := range usage.Lines {
		if usage.Lines[i].SourceID == id {
			line = &usage.Lines[i]
		}
	}
	require.NotNil(t, line)
	assert.True(t, line.Free)
	for _, b := range usage.Budgets {
		assert.NotEqual(t, id, b.SourceID)
	}

	runs, err := f.a.GetAIRuns(0)
	require.NoError(t, err)
	var parts []RunLine
	for _, run := range runs {
		if run.Kind == "describe" {
			parts = append(parts, run)
		}
	}
	require.Len(t, parts, 2)
	assert.False(t, parts[0].CountedLater)
	assert.True(t, parts[1].CountedLater)
	assert.Zero(t, parts[1].Tokens)
	assert.Positive(t, parts[0].Tokens)
}

// What was paid for keeps its figures when the provider's address later moves to
// this computer.
func TestPaidUseStaysPaidAfterTheAddressMoves(t *testing.T) {
	f := newCloudApp(t, 3)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	input := AIProviderInput{
		Profile: "custom", Name: "Mine", BaseURL: "https://models.invalid/v1", Model: "m",
		PriceIn: "100", PriceOut: "100",
	}
	id, err := f.a.SaveAIProvider(input)
	require.NoError(t, err)
	f.server.Script(llmtest.Answer(probeAnswer))
	_, err = f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.NoError(t, f.agree(id))
	require.NoError(t, f.a.UseAIProvider(id))
	job := f.run(scopeMissing)
	require.Equal(t, jobs.Done, job.State, job.Message)

	input.ID, input.BaseURL, input.PriceIn, input.PriceOut = id, "http://localhost:1234/v1", "", ""
	_, err = f.a.SaveAIProvider(input)
	require.NoError(t, err)

	usage, err := f.a.GetAIUsage("")
	require.NoError(t, err)
	var paid int
	for _, line := range usage.Lines {
		if line.SourceID == id {
			paid++
			assert.Positive(t, line.CostUSD)
			assert.False(t, line.Free)
		}
	}
	assert.Equal(t, 1, paid)
	require.NotNil(t, usage.LastRun)
	assert.Positive(t, usage.LastRun.CostUSD)
	assert.False(t, usage.LastRun.Free)
}
