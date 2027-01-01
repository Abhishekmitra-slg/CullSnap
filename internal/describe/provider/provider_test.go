package provider_test

import (
	"bytes"
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/describe"
	"cullsnap/internal/describe/provider"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/logger"
	"cullsnap/internal/secrets"
	"cullsnap/internal/storage"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	marker      = "sk-MARKER0123456789abcdefSECRET"
	goodScore   = `{"aesthetic":0.8,"composition":0.7,"expression":0.6,"technical_quality":0.9,"scene_type":"portrait","issues":["a","b","c","d"],"explanation":"sharp eyes"}`
	goodRanking = `{"ranked":[{"rank":1,"photo_index":2,"score":0.9,"notes":"best"},{"rank":2,"photo_index":1,"score":0.4,"notes":"soft"},{"rank":3,"photo_index":2,"score":0.1,"notes":"again"}],"explanation":"the second is sharper"}`
	pictureToks = 800
	secretPath  = "/home/somebody/Pictures/2026-wedding/IMG_0001.JPG"
)

// syncBuffer collects the log of several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fastClock lets no test wait: each timer moves the time forward and fires.
type fastClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fastClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fastClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

type fixture struct {
	server *llmtest.Server
	remote *provider.Remote
	run    *budget.Run
	store  *storage.SQLiteStore
	dir    string
	log    *syncBuffer

	mu            sync.Mutex
	sending, most int
}

func price() budget.Price {
	return budget.Price{Input: 100, Output: 500, Known: true}
}

func newFixture(t *testing.T, workers int, runCap budget.Money) *fixture {
	t.Helper()
	f := &fixture{server: llmtest.New(t), dir: t.TempDir(), log: &syncBuffer{}}
	before := logger.Log
	logger.Log = slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { logger.Log = before })

	key, err := secrets.NewKey(marker)
	require.NoError(t, err)
	profile, ok := llm.ProfileByID("custom")
	require.True(t, ok)
	asked, err := providers.New(f.server.Endpoint(profile, key))
	require.NoError(t, err)

	f.store, err = storage.NewSQLiteStore(filepath.Join(f.dir, "db.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.store.Close() })

	f.run, err = budget.NewRun(f.store,
		budget.Entry{RunID: "run-1", ProviderID: "p1", ProviderName: "Fake", Model: "test-model"},
		price(), func() (budget.Limits, error) { return budget.Limits{RunCost: runCap}, nil })
	require.NoError(t, err)

	f.remote, err = provider.NewRemote(provider.RemoteConfig{
		Provider: asked,
		Probe:    llm.Probe{Model: "test-model", Dialect: profile.Dialect, PictureTokens: pictureToks},
		Load: func(context.Context, string) (image.Image, error) {
			return image.NewRGBA(image.Rect(0, 0, 40, 30)), nil
		},
		Run:     f.run,
		Gate:    llm.NewGateWithClock(workers, &fastClock{now: time.Now()}),
		Price:   price(),
		Profile: "custom",
		Name:    "Fake",
		Sending: func(n int) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.sending += n
			f.most = max(f.most, f.sending)
		},
	})
	require.NoError(t, err)
	return f
}

func (f *fixture) score(ctx context.Context) (*describe.VLMScore, error) {
	return f.remote.ScorePhoto(ctx, describe.ScoreRequest{PhotoPath: secretPath, FaceCount: 1, Sharpness: 0.5})
}

func (f *fixture) usage(t *testing.T) (total budget.UsageRow) {
	t.Helper()
	month := time.Now().Format("2006-01")
	rows, err := f.store.AIUsageRows(month, month)
	require.NoError(t, err)
	for i := range rows {
		r := &rows[i]
		total.Requests += r.Requests
		total.Photos += r.Photos
		total.InputTokens += r.InputTokens
		total.OutputTokens += r.OutputTokens
		total.Cost += r.Cost
		total.ReservedCost += r.ReservedCost
		total.ReservedTokens += r.ReservedTokens
	}
	return total
}

func TestRemoteDescribes(t *testing.T) {
	f := newFixture(t, 1, budget.USD)
	long := strings.Replace(goodScore, "sharp eyes", strings.Repeat("é", 3000), 1)
	f.server.Script(llmtest.Answer(long))

	got, err := f.remote.ScorePhoto(t.Context(), describe.ScoreRequest{
		PhotoPath: secretPath, FaceCount: 2, CustomInstructions: "Prefer candid moments.",
		Context: "SECRETCONTEXT", Metadata: map[string]string{"gps": "SECRETPLACE"},
	})
	require.NoError(t, err)
	assert.Equal(t, 0.8, got.Aesthetic)
	assert.Len(t, got.Issues, 3)
	assert.Equal(t, 2000, len([]rune(got.Explanation)))
	assert.Equal(t, 110, got.TokensUsed)

	require.Equal(t, 1, f.server.Count())
	body := string(f.server.Requests()[0].Body)
	for _, absent := range []string{"IMG_0001", "wedding", "SECRETCONTEXT", "SECRETPLACE", "Sharpness score", marker} {
		assert.NotContains(t, body, absent)
	}
	var sent struct {
		MaxTokens int `json:"max_tokens"`
		Messages  []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &sent))
	assert.Equal(t, 4096, sent.MaxTokens)
	var system string
	require.NoError(t, json.Unmarshal(sent.Messages[0].Content, &system))
	assert.Equal(t, describe.SystemPrompt("Prefer candid moments."), system)
	assert.Contains(t, string(sent.Messages[1].Content), "Detected faces: 2")

	u := f.usage(t)
	assert.EqualValues(t, 1, u.Requests)
	assert.EqualValues(t, 1, u.Photos)
	assert.EqualValues(t, 100*100+10*500, u.Cost)
	assert.Zero(t, u.ReservedCost)
	assert.Equal(t, 1, f.most)
	assert.Zero(t, f.sending)
	assert.Equal(t, describe.ModelInfo{Name: "test-model", Backend: "custom"}, f.remote.ProviderModelInfo())
}

func TestRemoteRanks(t *testing.T) {
	f := newFixture(t, 1, budget.USD)
	f.server.Script(llmtest.Answer(goodRanking))

	got, err := f.remote.RankPhotos(t.Context(), describe.RankRequest{
		PhotoPaths: []string{"/a.jpg", "/b.jpg"}, PhotoScores: make([]describe.PhotoContext, 2),
	})
	require.NoError(t, err)
	require.Len(t, got.Ranked, 2, "a photo ranked twice counts once")
	assert.Equal(t, "/b.jpg", got.Ranked[0].PhotoPath)
	assert.Equal(t, 2, strings.Count(string(f.server.Requests()[0].Body), "data:image/jpeg;base64,"))
	assert.Zero(t, f.usage(t).Photos)

	_, err = f.remote.RankPhotos(t.Context(), describe.RankRequest{PhotoPaths: []string{"/a.jpg", "/b.jpg"}})
	assert.Error(t, err)
	assert.Equal(t, 1, f.server.Count())
}

func TestRemoteHoldsAnUpperBound(t *testing.T) {
	f := newFixture(t, 1, budget.USD)
	f.server.Script(llmtest.Complete(llmtest.Completion{Text: goodScore, NoUsage: true}))
	_, err := f.score(t.Context())
	require.NoError(t, err)

	// Success without known usage keeps the whole hold.
	u := f.usage(t)
	assert.Zero(t, u.Requests)
	body := f.server.Requests()[0].Body
	textBytes := len(body) - bytes.Count(body, []byte("base64,"))*200
	assert.Greater(t, u.ReservedTokens, int64(pictureToks*5/4+400+4096))
	assert.Less(t, u.ReservedTokens, int64(pictureToks*5/4+400+4096+textBytes))
}

func TestRemoteFailures(t *testing.T) {
	bad := llmtest.Answer("no idea")
	cut := llmtest.Complete(llmtest.Completion{Text: `{"aesthetic":0.`, Finish: "length"})
	good := llmtest.Answer(goodScore)

	for _, tt := range []struct {
		name     string
		steps    []llmtest.Step
		requests int
		target   error    // errors.Is
		kind     llm.Kind // of a *llm.Error
		stop     provider.StopReason
		ok       bool
		kept     bool // a hold stays
	}{
		{name: "unreadable twice", steps: []llmtest.Step{bad, bad}, requests: 2, target: provider.ErrUnreadable},
		{name: "cut off then good", steps: []llmtest.Step{cut, good}, requests: 2, ok: true},
		{name: "invalid JSON then good", steps: []llmtest.Step{llmtest.InvalidJSON(), good}, requests: 2, ok: true, kept: true},
		{name: "error inside twice", steps: []llmtest.Step{llmtest.ErrorInside(), llmtest.ErrorInside()}, requests: 2, target: provider.ErrUnreadable, kept: true},
		{name: "refused", steps: []llmtest.Step{llmtest.Complete(llmtest.Completion{Refusal: "no"})}, requests: 1, target: provider.ErrRefused},
		{name: "rate limit then good", steps: []llmtest.Step{llmtest.RetryAfter(-1), good}, requests: 2, ok: true},
		{name: "unavailable four times", steps: []llmtest.Step{
			llmtest.Error(503, "x", ""), llmtest.Error(503, "x", ""), llmtest.Error(503, "x", ""), llmtest.Error(503, "x", ""),
		}, requests: 4, kind: llm.Unavailable},
		{name: "bad request", steps: []llmtest.Step{llmtest.Error(400, "x", "")}, requests: 1, kind: llm.BadRequest},
		{name: "too large", steps: []llmtest.Step{llmtest.Error(413, "x", "")}, requests: 1, kind: llm.TooLarge},
		{name: "dialect changed", steps: []llmtest.Step{llmtest.Error(400, "x", "max_tokens")}, requests: 1, stop: llm.StopRefused},
		{name: "key refused", steps: []llmtest.Step{llmtest.Error(401, "x", "")}, requests: 1, stop: llm.StopAuth},
		{name: "every field is the key", steps: []llmtest.Step{llmtest.KeyEverywhere(401)}, requests: 1, stop: llm.StopAuth},
		{name: "no credit", steps: []llmtest.Step{llmtest.Error(402, "x", "")}, requests: 1, stop: llm.StopNoCredit},
		{name: "no model", steps: []llmtest.Step{llmtest.Error(404, "x", "")}, requests: 1, stop: llm.StopNoModel},
		{name: "redirect", steps: []llmtest.Step{llmtest.Redirect("https://elsewhere.invalid/")}, requests: 1, stop: llm.StopRedirect},
		{name: "long wait", steps: []llmtest.Step{llmtest.RetryAfter(3600)}, requests: 1, stop: llm.StopLongWait},
		{name: "connection dropped", steps: []llmtest.Step{llmtest.Drop()}, requests: 1, kind: llm.Unknown, kept: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, 1, budget.USD)
			f.server.Script(tt.steps...)

			got, err := f.score(t.Context())
			assert.Equal(t, tt.requests, f.server.Count())
			assert.Equal(t, tt.kept, f.usage(t).ReservedCost > 0, "a hold stays")
			assert.Zero(t, f.sending)

			var stop *provider.StopError
			switch {
			case tt.ok:
				require.NoError(t, err)
				assert.NotNil(t, got)
				return
			case tt.stop != "":
				require.ErrorAs(t, err, &stop)
				assert.Equal(t, tt.stop, stop.Reason)
				_, again := f.score(t.Context())
				assert.ErrorIs(t, again, err)
				assert.Equal(t, tt.requests, f.server.Count(), "nothing is sent after a stop")
			case tt.target != nil:
				assert.ErrorIs(t, err, tt.target)
				assert.NotErrorAs(t, err, &stop)
			default:
				var failed *llm.Error
				require.ErrorAs(t, err, &failed)
				assert.Equal(t, tt.kind, failed.Kind)
				assert.NotErrorAs(t, err, &stop)
			}
			assert.Nil(t, got, "a failure gives nothing that could replace a description")
		})
	}
}

func TestRemoteStopsAfterUnreadablePhotos(t *testing.T) {
	f := newFixture(t, 1, budget.USD)
	f.server.Default(llmtest.Answer("no idea"))
	for photo := 1; photo <= 5; photo++ {
		_, err := f.score(t.Context())
		require.ErrorIs(t, err, provider.ErrUnreadable)
		var stop *provider.StopError
		assert.Equal(t, photo == 5, errors.As(err, &stop), "photo %d", photo)
	}
	_, err := f.score(t.Context())
	var stop *provider.StopError
	require.ErrorAs(t, err, &stop)
	assert.Equal(t, provider.StopUnreadable, stop.Reason)
	assert.Equal(t, 10, f.server.Count())
}

func TestRemoteStopsAtTheLimit(t *testing.T) {
	f := newFixture(t, 1, 1000) // less than one request holds
	_, err := f.score(t.Context())
	var stop *provider.StopError
	require.ErrorAs(t, err, &stop)
	assert.Equal(t, provider.StopLimit, stop.Reason)
	assert.ErrorIs(t, err, budget.ErrLimit)
	assert.Zero(t, f.server.Count())
}

func TestRemoteKeepsHoldsWhenStopped(t *testing.T) {
	const workers = 4
	f := newFixture(t, workers, budget.USD)
	f.server.Default(llmtest.Silence())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	errs := make(chan error, workers)
	for range workers {
		go func() {
			_, err := f.score(ctx)
			errs <- err
		}()
	}
	require.Eventually(t, func() bool { return f.server.Count() == workers }, 5*time.Second, 5*time.Millisecond)
	cancel()
	for range workers {
		select {
		case err := <-errs:
			assert.ErrorIs(t, err, context.Canceled)
		case <-time.After(2 * time.Second):
			t.Fatal("a worker did not end")
		}
	}
	u := f.usage(t)
	assert.Positive(t, u.ReservedCost)
	assert.Equal(t, f.run.Spent().Cost, u.ReservedCost)
}

func TestRemoteNeverShowsTheKey(t *testing.T) {
	var seen []string
	var files, log string
	for _, step := range []llmtest.Step{
		llmtest.Answer(goodScore), llmtest.Answer("the key is " + marker),
		llmtest.Answer(strings.Replace(goodScore, "sharp eyes", marker, 1)),
		llmtest.Error(400, "x", ""), llmtest.Error(401, "x", ""), llmtest.KeyEverywhere(400),
		llmtest.KeyEverywhere(500), llmtest.ErrorInside(), llmtest.InvalidJSON(), llmtest.CutOffJSON(),
		llmtest.WrongContentType(), llmtest.RetryAfter(-1), llmtest.Raw(http.StatusOK, "application/json", marker),
	} {
		f := newFixture(t, 1, budget.USD)
		f.server.Default(step)
		got, err := f.score(t.Context())
		seen = append(seen, fmt.Sprintf("%v|%+v|%#v|%+v", err, err, err, got))
		require.NoError(t, f.store.Close())
		entries, readErr := os.ReadDir(f.dir)
		require.NoError(t, readErr)
		for _, entry := range entries {
			data, readErr := os.ReadFile(filepath.Join(f.dir, entry.Name()))
			require.NoError(t, readErr)
			files += string(data)
		}
		log += f.log.String()
	}
	assert.NotEmpty(t, log)
	all := strings.Join(seen, "\n") + files + log
	for _, secret := range []string{marker, "MARKER0123456789", base64.StdEncoding.EncodeToString([]byte(marker))} {
		assert.NotContains(t, all, secret)
	}
}
