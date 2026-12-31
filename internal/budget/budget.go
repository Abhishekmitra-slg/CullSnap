// Package budget keeps spending on AI providers within its limits. Before a
// request is sent, its worst case is reserved in a lasting ledger; afterwards
// the real cost replaces it. So the limits hold whatever number of requests or
// CullSnap windows is active, and a crash leaves the worst case counted.
package budget

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Limits that apply to one request. For the month's, 0 means that the person
// chose no budget, and a negative one allows nothing. The run's are its cap: at
// least one is above 0, and 0 in the other means that it does not bound.
type Limits struct {
	MonthCost, RunCost     Money
	MonthTokens, RunTokens int64
}

// Entry is the row that a request counts in.
type Entry struct {
	RunID, Stage, Month string // Month is "2026-12", local time, when it was reserved

	ProviderID, ProviderName, Model string

	Priced bool
}

// Ledger is the lasting record; internal/storage implements it.
type Ledger interface {
	// ReserveAIUsage adds hold if every limit still allows it, in one statement.
	ReserveAIUsage(e Entry, hold Amount, limits Limits) (bool, error)
	// SettleAIUsage replaces hold by actual. requests is 0 if nothing was billed.
	SettleAIUsage(e Entry, hold, actual Amount, requests, photos int) error
	// AIUsageOfMonth is what counts against the month's limits, open holds included.
	AIUsageOfMonth(providerID, month string) (Usage, error)
}

// UsageRow is the record of one stage of one run in one month. Everything that is
// shown about use is summed from these rows.
type UsageRow struct {
	Entry

	Requests, Photos, InputTokens, OutputTokens int64

	Cost           Money
	ReservedCost   Money // of holds that have not ended, spent as far as anyone knows
	ReservedTokens int64
	UpdatedAt      int64 // Unix seconds
}

// Usage is what one provider was used for in one month.
type Usage struct {
	Requests, Photos, InputTokens, OutputTokens int64

	Cost     Money
	Unpriced bool // some of it has no known price, so Cost is too low
}

// The scopes of a LimitError.
const (
	ScopeMonth = "month"
	ScopeRun   = "run"
)

// ErrTooLong says that a request has more input than the price holds for, so that
// its hold would be too small.
var ErrTooLong = errors.New("request is too long for the price of this model")

// ErrNoCap says that the limits of a run would not stop it.
var ErrNoCap = errors.New("a run needs a cap")

// ErrLimit is what every *LimitError is, for errors.Is.
var ErrLimit = errors.New("spending limit reached")

// LimitError says which limit leaves no room for another request.
type LimitError struct{ Scope string } // ScopeMonth or ScopeRun

func (e *LimitError) Error() string {
	return fmt.Sprintf("the spending limit of this %s is reached", e.Scope)
}

// Is makes errors.Is(err, ErrLimit) true.
func (e *LimitError) Is(target error) bool { return target == ErrLimit }

// Run reserves and settles the requests of one confirmed run. It is safe for
// concurrent use.
type Run struct {
	ledger Ledger
	entry  Entry
	price  Price
	limits func() (Limits, error)
	now    func() time.Time

	// mu guards what follows. Reserve holds it from reading open until the
	// ledger has answered and open is raised, so that no wake-up is lost.
	mu         sync.Mutex
	open       int           // holds that have not ended
	ended      chan struct{} // closed and replaced whenever a hold ends
	inputFloor int64         // least input tokens to hold, once a hold was too low
	spent      Amount        // settled, kept and still open
}

// NewRun starts counting for e.RunID, which must be random, so that a run never
// adds to the rows of an earlier one. A run that goes on after a pause passes the
// same id, and the ledger holds both parts to one cap. Stage, Month and Priced of
// e are set by the run.
//
// limits is asked before every request, so that a budget the person changes
// meanwhile counts from the next one. Every run has a cap, checked here and at
// each Reserve, else ErrNoCap: RunCost or RunTokens above 0 and neither negative.
// Holds cost nothing where the price is unknown or zero, so that such a run needs
// RunTokens.
func NewRun(ledger Ledger, e Entry, price Price, limits func() (Limits, error)) (*Run, error) {
	if limits == nil {
		return nil, fmt.Errorf("budget: %w", ErrNoCap)
	}
	e.Priced = price.Known
	r := &Run{
		ledger: ledger,
		entry:  e,
		price:  price,
		limits: limits,
		now:    time.Now,
		ended:  make(chan struct{}),
	}
	if _, err := r.currentLimits(); err != nil {
		return nil, err
	}
	return r, nil
}

// currentLimits asks for the limits and refuses those that would not stop the run.
func (r *Run) currentLimits() (Limits, error) {
	l, err := r.limits()
	if err != nil {
		return Limits{}, fmt.Errorf("budget: failed to read the limits: %w", err)
	}
	free := !r.price.Known || (r.price.Input <= 0 && r.price.Output <= 0)
	if l.RunCost < 0 || l.RunTokens < 0 || (l.RunTokens == 0 && (l.RunCost == 0 || free)) {
		return Limits{}, fmt.Errorf("budget: %w, got cost %d and tokens %d (price known: %t)",
			ErrNoCap, l.RunCost, l.RunTokens, r.price.Known)
	}
	return l, nil
}

// Hold is the reserved worst case of one request.
type Hold struct {
	run    *Run
	entry  Entry
	amount Amount
	done   bool // guarded by run.mu
}

// Reserve holds the worst case of a request. If the limit leaves no room while
// other requests are out, it waits for them, since they usually cost less than
// they hold. It returns a *LimitError once waiting can't help, and ErrTooLong for
// more input than the price holds for.
func (r *Run) Reserve(ctx context.Context, stage string, maxInput, maxOutput int64) (*Hold, error) {
	if r.entry.RunID == "" {
		return nil, errors.New("budget: a run needs an id")
	}
	for {
		// Asked without holding r.mu, so that it may take its time.
		limits, err := r.currentLimits()
		if err != nil {
			return nil, err
		}
		hold, ended, err := r.tryReserve(ctx, limits, stage, maxInput, maxOutput)
		if err != nil || hold != nil {
			return hold, err
		}
		if logger.Log != nil {
			logger.Log.Debug("budget: waiting for open requests", "stage", stage)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ended:
		}
	}
}

// tryReserve returns a hold, or the channel to wait on before trying again, or
// an error.
func (r *Run) tryReserve(ctx context.Context, limits Limits, stage string, maxInput, maxOutput int64) (*Hold, <-chan struct{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	entry := r.entry
	entry.Stage = stage
	entry.Month = r.now().Local().Format("2006-01")
	input := max(maxInput, r.inputFloor)
	if r.price.MaxInput > 0 && input > r.price.MaxInput {
		return nil, nil, fmt.Errorf("budget: %w: %d input tokens, at most %d", ErrTooLong, input, r.price.MaxInput)
	}
	amount := r.price.Of(input, maxOutput)

	granted, err := r.ledger.ReserveAIUsage(entry, amount, limits)
	if err != nil {
		return nil, nil, fmt.Errorf("budget: failed to reserve: %w", err)
	}
	if granted {
		r.open++
		r.spent = r.spent.plus(amount)
		return &Hold{run: r, entry: entry, amount: amount}, nil, nil
	}
	if r.open > 0 {
		return nil, r.ended, nil
	}
	refusal := &LimitError{Scope: r.refusingScope(limits, entry, amount)}
	if logger.Log != nil {
		logger.Log.Debug("budget: limit reached", "scope", refusal.Scope, "stage", stage,
			"provider", entry.ProviderID, "holdCost", int64(amount.Cost),
			"holdTokens", amount.InputTokens+amount.OutputTokens)
	}
	return nil, nil, refusal
}

// refusingScope tells which limit refused hold: the month's if it has no room,
// else the run's.
func (r *Run) refusingScope(l Limits, e Entry, hold Amount) string {
	used, err := r.ledger.AIUsageOfMonth(e.ProviderID, e.Month)
	if err != nil {
		if logger.Log != nil {
			logger.Log.Warn("budget: failed to read the month's use", "error", err)
		}
		return ScopeRun
	}
	if l.MonthCost != 0 && used.Cost+hold.Cost > l.MonthCost {
		return ScopeMonth
	}
	tokens := used.InputTokens + used.OutputTokens + hold.InputTokens + hold.OutputTokens
	if l.MonthTokens != 0 && tokens > l.MonthTokens {
		return ScopeMonth
	}
	return ScopeRun
}

// Settle, Release and Keep end a hold. Exactly one of them takes effect; later
// calls do nothing.

// Settle replaces the hold by what the provider billed. Call Keep instead if the
// answer did not say. If the settle can't be written, the hold stays in the
// ledger and so counts in full.
func (h *Hold) Settle(actual Amount, photos int) error {
	return h.settle(actual.bounded(), 1, max(photos, 0))
}

// Release drops the hold of a request that was certainly not billed.
func (h *Hold) Release() error {
	return h.settle(Amount{}, 0, 0)
}

// Keep leaves the hold in the ledger, for a request that may have been billed:
// it counts in full.
func (h *Hold) Keep() error {
	if !h.claim() {
		return nil
	}
	h.run.end(h, h.amount)
	if logger.Log != nil {
		logger.Log.Debug("budget: hold kept", "stage", h.entry.Stage, "cost", int64(h.amount.Cost))
	}
	return nil
}

// claim reports whether this call is the one that ends the hold.
func (h *Hold) claim() bool {
	h.run.mu.Lock()
	defer h.run.mu.Unlock()
	first := !h.done
	h.done = true
	return first
}

func (h *Hold) settle(actual Amount, requests, photos int) error {
	if !h.claim() {
		return nil
	}
	// The ledger is written before the waiters are woken.
	if err := h.run.ledger.SettleAIUsage(h.entry, h.amount, actual, requests, photos); err != nil {
		h.run.end(h, h.amount)
		return fmt.Errorf("budget: failed to settle: %w", err)
	}
	h.run.end(h, actual)
	return nil
}

// end counts what the hold turned into and wakes the waiting reservations.
func (r *Run) end(h *Hold, actual Amount) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.open--
	r.spent = r.spent.minus(h.amount).plus(actual)

	held := h.amount
	// A price of its own that the provider reports can differ without more tokens.
	if actual.InputTokens > held.InputTokens || actual.OutputTokens > held.OutputTokens || actual.Cost > held.Cost {
		if actual.InputTokens > held.InputTokens {
			r.inputFloor = max(r.inputFloor, bounded(actual.InputTokens+(actual.InputTokens+3)/4))
		}
		if logger.Log != nil {
			logger.Log.Warn("budget: a request used more than was held for it", "stage", h.entry.Stage,
				"model", h.entry.Model,
				"heldInput", held.InputTokens, "input", actual.InputTokens,
				"heldOutput", held.OutputTokens, "output", actual.OutputTokens,
				"heldCost", int64(held.Cost), "cost", int64(actual.Cost))
		}
	}

	close(r.ended)
	r.ended = make(chan struct{})
}

// Spent is what this Run has added to the ledger, open holds included.
func (r *Run) Spent() Amount {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.spent
}
