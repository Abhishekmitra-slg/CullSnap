// Package provider asks an AI provider with the person's own key to describe and
// rank photos.
package provider

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/describe"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/outbound"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// The most output tokens: a typical answer has 120 and 260, and the rest is
	// room for models that think first.
	scoreMaxOutput = 4096
	rankMaxOutput  = 8192

	// messageTokens is held for what a provider adds around each message.
	messageTokens = 200

	// The most characters of a remote model's words that are kept.
	maxExplanation = 2000
	maxNote        = 300
	maxIssues      = 3

	// So many photos in a row with unreadable answers stop the run.
	unreadableInARow = 5
	// How often one photo is asked for when the answer can't be read.
	answersPerPhoto = 2

	// The stages of the ledger.
	stageDescribe = "describe"
	stageRank     = "rank"
)

// The failures of one photo or group, which another one need not share. Their
// text holds nothing that the provider said.
var (
	// ErrRefused means that the model would not answer.
	ErrRefused = errors.New("vlm: the model would not answer")
	// ErrUnreadable means that two answers in a row could not be read.
	ErrUnreadable = errors.New("vlm: the model's answer can't be read")
)

// StopReason says why a run stops. It has the reasons of llm and those below.
type StopReason = llm.StopReason

// The reasons that llm does not know.
const (
	StopLimit      StopReason = "limit"      // a spending limit is reached
	StopLedger     StopReason = "ledger"     // spending can't be recorded
	StopUnreadable StopReason = "unreadable" // answers in a row can't be read
)

// StopError ends the run: no other photo can work now.
type StopError struct {
	Reason StopReason
	// Err is what decided it: a *llm.StopError (with the wait it asks for), a
	// *budget.LimitError (with its scope) or another error.
	Err error
}

func (e *StopError) Error() string { return "vlm: the run stops: " + string(e.Reason) }

// Unwrap returns what decided the stop.
func (e *StopError) Unwrap() error { return e.Err }

// RemoteConfig is what a Remote needs for one run.
type RemoteConfig struct {
	Provider llm.Provider
	Probe    llm.Probe // of the connection test: model, dialect, tokens of a picture
	Load     outbound.Source
	Run      *budget.Run
	Gate     *llm.Gate
	Price    budget.Price
	Profile  string    // the id of the provider's profile
	Name     string    // "OpenAI", for the log
	Sending  func(int) // +1 and -1 around each request; may be nil
	// Finishing says, once the run's context has ended, whether the requests that
	// are out may still finish, as after a pause. Nil: they are cut off.
	Finishing func() bool
}

// Remote asks a provider that the person has a key for. It serves one run and is
// safe for concurrent use. Once it has returned a *StopError it sends nothing
// more.
//
// It takes the person's instructions from each request, and sends of a request
// only the pictures, the number of faces, the sharpness, the earlier scores when
// ranking and those instructions.
type Remote struct {
	cfg RemoteConfig

	mu         sync.Mutex
	unreadable int // photos in a row
	stopped    *StopError
}

var _ describe.Describer = (*Remote)(nil)

// NewRemote returns the describer of one run.
func NewRemote(cfg RemoteConfig) (*Remote, error) {
	switch {
	case cfg.Provider == nil || cfg.Load == nil || cfg.Run == nil || cfg.Gate == nil:
		return nil, errors.New("vlm: a remote describer needs a provider, a loader, a budget and a gate")
	case cfg.Probe.Model == "" || cfg.Probe.PictureTokens <= 0:
		return nil, errors.New("vlm: the model has not been tested")
	}
	return &Remote{cfg: cfg}, nil
}

// ProviderModelInfo names the model; the backend is the provider's profile.
func (r *Remote) ProviderModelInfo() describe.ModelInfo {
	return describe.ModelInfo{Name: r.cfg.Probe.Model, Backend: r.cfg.Profile}
}

// ScorePhoto describes the photo at req.PhotoPath, which is the original.
func (r *Remote) ScorePhoto(ctx context.Context, req describe.ScoreRequest) (*describe.VLMScore, error) {
	if err := r.stop(); err != nil {
		return nil, err
	}
	pictures, err := r.pictures(ctx, []string{req.PhotoPath})
	if err != nil {
		return nil, err
	}
	system, user := describe.SystemPrompt(req.CustomInstructions), describe.Stage4Prompt(describe.Stage4Input{
		FaceCount:      req.FaceCount,
		SharpnessScore: req.Sharpness,
		SharpnessKnown: req.Sharpness > 0, // a stored 0 means not measured
	})

	var score *describe.VLMScore
	tokens, err := r.ask(ctx, stageDescribe, 1, llm.Request{
		System: system, Text: user, Pictures: pictures,
		Schema: describe.ScoreSchema, Name: describe.ScoreSchemaName, MaxOutput: scoreMaxOutput,
	}, func(text string) bool {
		s, err := readScore(text)
		score = s
		return err == nil
	})
	if err != nil {
		return nil, err
	}
	score.TokensUsed = tokens
	return score, nil
}

// RankPhotos ranks the photos at req.PhotoPaths, which are the originals.
// req.PhotoScores has one entry for each.
func (r *Remote) RankPhotos(ctx context.Context, req describe.RankRequest) (*describe.RankingResult, error) {
	if err := r.stop(); err != nil {
		return nil, err
	}
	if len(req.PhotoPaths) < 2 || len(req.PhotoScores) != len(req.PhotoPaths) {
		return nil, fmt.Errorf("vlm: a ranking needs at least 2 photos with their scores, got %d and %d",
			len(req.PhotoPaths), len(req.PhotoScores))
	}
	pictures, err := r.pictures(ctx, req.PhotoPaths)
	if err != nil {
		return nil, err
	}
	system, user := describe.RankPrompts(req, "")

	var result *describe.RankingResult
	tokens, err := r.ask(ctx, stageRank, 0, llm.Request{
		System: system, Text: user, Pictures: pictures,
		Schema: describe.RankingSchema, Name: describe.RankingSchemaName, MaxOutput: rankMaxOutput,
	}, func(text string) bool {
		res, err := readRanking(text, req.PhotoPaths)
		result = res
		return err == nil
	})
	if err != nil {
		return nil, err
	}
	result.TokensUsed = tokens
	return result, nil
}

// pictures makes the copies that may leave the computer.
func (r *Remote) pictures(ctx context.Context, paths []string) ([][]byte, error) {
	out := make([][]byte, 0, len(paths))
	for _, path := range paths {
		p, err := outbound.Make(ctx, r.cfg.Load, path, outbound.LongEdge)
		if err != nil {
			return nil, fmt.Errorf("vlm: no picture to send: %w", err)
		}
		out = append(out, p.JPEG)
	}
	return out, nil
}

// inputBound is the most input tokens that a request can have: 1.25 times what
// the test's picture took for each picture, one token for each byte of all text
// (no tokenizer makes more), and an allowance for each of the two messages.
func (r *Remote) inputBound(req llm.Request) int64 {
	picture := r.cfg.Probe.PictureTokens + (r.cfg.Probe.PictureTokens+3)/4
	text := len(req.System) + len(req.Text) + len(req.Name) + len(req.Schema)
	return int64(len(req.Pictures))*picture + int64(text) + 2*messageTokens
}

// ask sends req until read accepts an answer, the photo has failed or the run
// stops. photos is what a readable answer counts for in the ledger. It returns
// the tokens that all attempts used, as far as the provider told.
func (r *Remote) ask(ctx context.Context, stage string, photos int, req llm.Request, read func(string) bool) (int, error) {
	req.Model, req.Dialect = r.cfg.Probe.Model, r.cfg.Probe.Dialect
	maxInput := r.inputBound(req)

	try := r.cfg.Gate.Try()
	defer try.Leave() // no effect after Done

	tokens, unreadable := 0, 0
	for {
		if err := r.stop(); err != nil {
			return tokens, err
		}
		if err := try.Enter(ctx); err != nil {
			return tokens, r.gateError(ctx, err)
		}
		hold, err := r.cfg.Run.Reserve(ctx, stage, maxInput, int64(req.MaxOutput))
		if err != nil {
			try.Leave()
			return tokens, r.reserveError(ctx, err)
		}
		if err := r.stop(); err != nil { // another worker stopped meanwhile
			r.record(hold.Release())
			return tokens, err
		}
		out := r.send(ctx, req, hold, photos, read)
		tokens += out.tokens

		var failed *llm.Error
		isFailed := errors.As(out.err, &failed)
		bad := out.err == nil && !out.readable || isFailed && failed.Kind == llm.BadAnswer
		// An answer that arrived counts as a success for the gate, readable or not.
		retry, stop := try.Done(out.err)
		switch {
		case ctx.Err() != nil && (out.err != nil || !out.readable):
			return tokens, ctx.Err()
		case stop != nil:
			return tokens, r.gateError(ctx, stop)
		case out.err != nil && !isFailed:
			// The provider made no request: it would fail the same for every photo.
			return tokens, r.stopWith(llm.StopRefused, out.err)
		case out.refused:
			return tokens, ErrRefused
		case bad:
			if logger.Log != nil {
				logger.Log.Debug("vlm: the answer can't be read", "provider", r.cfg.Name, "stage", stage)
			}
			if unreadable++; unreadable < answersPerPhoto {
				continue
			}
			return tokens, r.unreadablePhoto()
		case out.err == nil:
			r.mu.Lock()
			r.unreadable = 0
			r.mu.Unlock()
			return tokens, nil
		case !retry:
			return tokens, fmt.Errorf("vlm: %s: %w", r.cfg.Name, out.err)
		}
	}
}

// sentOutcome is what one request brought.
type sentOutcome struct {
	err      error
	refused  bool
	readable bool
	tokens   int
}

// send sends one request and ends its hold.
func (r *Remote) send(ctx context.Context, req llm.Request, hold *budget.Hold, photos int, read func(string) bool) (out sentOutcome) {
	// A hold that nothing ended, such as after a panic, counts in full.
	defer func() { r.record(hold.Keep()) }()
	if err := ctx.Err(); err != nil {
		r.record(hold.Release())
		return sentOutcome{err: err}
	}

	if r.cfg.Sending != nil {
		r.cfg.Sending(1)
		defer r.cfg.Sending(-1)
	}
	reqCtx, done := r.requestContext(ctx)
	defer done()
	resp, err := r.cfg.Provider.Complete(reqCtx, req)

	out.err = err
	if err == nil {
		switch resp.Finish {
		case llm.FinishRefused:
			out.refused = true
		case llm.FinishDone:
			out.readable = read(resp.Text)
		}
	}

	var failed *llm.Error
	switch u := resp.Usage; {
	case u.Known:
		out.tokens = int(u.Input + u.Output)
		amount := u.BilledPrice(r.cfg.Price).Of(u.Input, u.Output)
		if u.HasCost {
			amount.Cost = u.Cost
		}
		counted := 0
		if out.readable {
			counted = photos
		}
		r.record(hold.Settle(amount, counted))
	// A request that never left is free, also when it was cut off. Of a cut one,
	// an error that says nothing leaves that open.
	case errors.As(err, &failed) && failed.Billed == llm.BilledNo,
		err != nil && !errors.As(err, &failed) && reqCtx.Err() == nil:
		r.record(hold.Release())
	default:
		r.record(hold.Keep())
	}
	return out
}

// finishGrace is the longest that a request may go on after a pause, and
// finishPoll how often it is asked whether it still may.
const (
	finishGrace = 30 * time.Second
	finishPoll  = 100 * time.Millisecond
)

// requestContext is the context of one request. A request that is cut off counts
// at its worst case, since the provider may bill it, and a few of those use up
// what was confirmed for a run. So while Finishing, one that is out is waited for.
func (r *Remote) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	out, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		defer cancel()
		grace := time.NewTimer(finishGrace)
		defer grace.Stop()
		poll := time.NewTicker(finishPoll)
		defer poll.Stop()
		for r.cfg.Finishing != nil && r.cfg.Finishing() {
			select {
			case <-out.Done():
				return
			case <-grace.C:
				return
			case <-poll.C:
			}
		}
	})
	return out, func() {
		stop()
		cancel()
	}
}

// record logs a hold that could not be ended; it then counts in full.
func (r *Remote) record(err error) {
	if err != nil && logger.Log != nil {
		logger.Log.Warn("vlm: failed to record the use of a request", slog.Any("error", err))
	}
}

// stop returns the *StopError of this run, or nil.
func (r *Remote) stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped == nil {
		return nil
	}
	return r.stopped
}

// stopWith stops the run. The first reason stays.
func (r *Remote) stopWith(reason StopReason, err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped == nil {
		r.stopped = &StopError{Reason: reason, Err: err}
		if logger.Log != nil {
			logger.Log.Debug("vlm: the run stops", "provider", r.cfg.Name, "reason", reason)
		}
	}
	return r.stopped
}

// gateError turns a stop of the gate into one of the run.
func (r *Remote) gateError(ctx context.Context, err error) error {
	var stop *llm.StopError
	if errors.As(err, &stop) {
		return r.stopWith(stop.Reason, stop)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (r *Remote) reserveError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, budget.ErrLimit):
		return r.stopWith(StopLimit, err)
	case errors.Is(err, budget.ErrTooLong): // this request only
		return fmt.Errorf("vlm: %w", err)
	}
	return r.stopWith(StopLedger, err)
}

// unreadablePhoto counts a photo whose answers can't be read.
func (r *Remote) unreadablePhoto() error {
	r.mu.Lock()
	r.unreadable++
	n := r.unreadable
	r.mu.Unlock()
	if n >= unreadableInARow {
		return r.stopWith(StopUnreadable, ErrUnreadable)
	}
	return ErrUnreadable
}

// readScore reads a description. Its errors may quote the answer, so they stay
// here.
func readScore(text string) (*describe.VLMScore, error) {
	s, err := describe.ParseVLMScore(text)
	if err != nil {
		return nil, err
	}
	if len(s.Issues) > maxIssues {
		s.Issues = s.Issues[:maxIssues]
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	s.Explanation = cut(s.Explanation, maxExplanation)
	s.SceneType = cut(s.SceneType, maxNote)
	for i := range s.Issues {
		s.Issues[i] = cut(s.Issues[i], maxNote)
	}
	return s, nil
}

// readRanking reads a ranking. One that ranks no photo can't be used, and of a
// photo that is ranked twice the first entry counts.
func readRanking(text string, paths []string) (*describe.RankingResult, error) {
	res, err := describe.ParseRankingResult(text, paths)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(res.Ranked))
	kept := res.Ranked[:0]
	for _, p := range res.Ranked {
		if seen[p.PhotoPath] {
			continue
		}
		seen[p.PhotoPath] = true
		p.Notes = cut(p.Notes, maxNote)
		kept = append(kept, p)
	}
	if len(kept) == 0 {
		return nil, ErrUnreadable
	}
	res.Ranked = kept
	res.Explanation = cut(res.Explanation, maxExplanation)
	return res, nil
}

// cut keeps at most n characters of s.
func cut(s string, n int) string {
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}
