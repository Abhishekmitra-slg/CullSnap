package budget_test

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/storage"
	"errors"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One token costs one unit in either direction, so cost and tokens are equal.
var unit = budget.Price{Input: 1, Output: 1, Known: true}

func openStore(t *testing.T, path string) *storage.SQLiteStore {
	t.Helper()
	store, err := storage.NewSQLiteStore(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func newStore(t *testing.T) *storage.SQLiteStore {
	t.Helper()
	return openStore(t, filepath.Join(t.TempDir(), "cullsnap.db"))
}

func entry(runID string) budget.Entry {
	return budget.Entry{RunID: runID, ProviderID: "openai-1", ProviderName: "OpenAI", Model: "m"}
}

// wide is a run cap that no test reaches.
const wide = int64(1) << 40

// fixed is a budget that does not change.
func fixed(l budget.Limits) func() (budget.Limits, error) {
	return func() (budget.Limits, error) { return l, nil }
}

func newRun(t *testing.T, ledger budget.Ledger, e budget.Entry, price budget.Price, limits budget.Limits) *budget.Run {
	t.Helper()
	run, err := budget.NewRun(ledger, e, price, fixed(limits))
	require.NoError(t, err)
	return run
}

func month(t *testing.T, ledger budget.Ledger, m string) budget.Usage {
	t.Helper()
	u, err := ledger.AIUsageOfMonth("openai-1", m)
	require.NoError(t, err)
	return u
}

func thisMonth() string { return time.Now().Format("2006-01") }

func scope(t *testing.T, err error) string {
	t.Helper()
	require.ErrorIs(t, err, budget.ErrLimit)
	var limit *budget.LimitError
	require.ErrorAs(t, err, &limit)
	return limit.Scope
}

func TestReserveRefusesAtEachLimit(t *testing.T) {
	tests := []struct {
		name   string
		limits budget.Limits
		scope  string
	}{
		{"month cost", budget.Limits{MonthCost: 10, RunTokens: wide}, budget.ScopeMonth},
		{"month tokens", budget.Limits{MonthTokens: 10, RunTokens: wide}, budget.ScopeMonth},
		{"run cost", budget.Limits{RunCost: 10, MonthCost: 100}, budget.ScopeRun},
		{"run tokens", budget.Limits{RunTokens: 10}, budget.ScopeRun},
		{"nothing allowed", budget.Limits{MonthCost: -1, RunCost: 10}, budget.ScopeMonth},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			run := newRun(t, newStore(t), entry("r"), unit, tc.limits)
			if tc.name != "nothing allowed" {
				hold, err := run.Reserve(context.Background(), "describe", 6, 4)
				require.NoError(t, err, "exactly the limit is allowed")
				require.NoError(t, hold.Settle(unit.Of(6, 4), 1))
			}
			_, err := run.Reserve(context.Background(), "describe", 1, 0)
			assert.Equal(t, tc.scope, scope(t, err))
		})
	}
}

func TestNewRunNeedsACap(t *testing.T) {
	tests := []struct {
		name   string
		limits budget.Limits
		ok     bool
	}{
		{"none", budget.Limits{}, false},
		{"only month budgets", budget.Limits{MonthCost: 10, MonthTokens: 10}, false},
		{"negative cost", budget.Limits{RunCost: -1, RunTokens: 10}, false},
		{"negative tokens", budget.Limits{RunCost: 10, RunTokens: -1}, false},
		{"cost", budget.Limits{RunCost: 1}, true},
		{"tokens", budget.Limits{RunTokens: 1}, true},
	}
	store := newStore(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			run, err := budget.NewRun(store, entry("r"), unit, fixed(tc.limits))
			if !tc.ok {
				require.ErrorIs(t, err, budget.ErrNoCap)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.ok, run != nil)
		})
	}
	_, err := budget.NewRun(store, entry("r"), unit, nil)
	require.ErrorIs(t, err, budget.ErrNoCap)
}

func TestFreeOrUnknownPriceNeedsATokenCap(t *testing.T) {
	store := newStore(t)
	for name, price := range map[string]budget.Price{
		"unknown": {Input: 1, Output: 1},
		"zero":    {Known: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := budget.NewRun(store, entry("r"), price, fixed(budget.Limits{RunCost: 100}))
			require.ErrorIs(t, err, budget.ErrNoCap)
			newRun(t, store, entry("r"), price, budget.Limits{RunCost: 100, RunTokens: 1})
		})
	}
}

func TestChangedLimitsCountFromTheNextRequest(t *testing.T) {
	store := newStore(t)
	limits := budget.Limits{MonthCost: 100, RunCost: 1000}
	var broken error
	run, err := budget.NewRun(store, entry("r"), unit, func() (budget.Limits, error) { return limits, broken })
	require.NoError(t, err)
	ctx := context.Background()
	reserve := func() error {
		h, err := run.Reserve(ctx, "describe", 60, 0)
		if err != nil {
			return err
		}
		return h.Keep()
	}

	require.NoError(t, reserve())
	assert.Equal(t, budget.ScopeMonth, scope(t, reserve()))
	limits.MonthCost = 200
	require.NoError(t, reserve())
	limits.MonthCost = 0 // no budget any more
	require.NoError(t, reserve())
	limits.RunCost = 200
	assert.Equal(t, budget.ScopeRun, scope(t, reserve()))

	limits = budget.Limits{}
	require.ErrorIs(t, reserve(), budget.ErrNoCap)
	broken = errors.New("no database")
	require.ErrorIs(t, reserve(), broken)
	assert.Equal(t, budget.Money(180), month(t, store, thisMonth()).Cost)
}

func TestTooLongForThePrice(t *testing.T) {
	store := newStore(t)
	price := budget.Price{Input: 1, Output: 1, MaxInput: 100, Known: true}
	run := newRun(t, store, entry("r"), price, budget.Limits{RunCost: 10_000})
	ctx := context.Background()

	_, err := run.Reserve(ctx, "describe", 101, 1)
	require.ErrorIs(t, err, budget.ErrTooLong)
	assert.Zero(t, month(t, store, thisMonth()).Cost, "nothing is reserved")

	hold, err := run.Reserve(ctx, "describe", 100, 500)
	require.NoError(t, err, "output does not count")
	// The raised bound for input counts too.
	require.NoError(t, hold.Settle(unit.Of(101, 1), 1))
	_, err = run.Reserve(ctx, "describe", 10, 1)
	require.ErrorIs(t, err, budget.ErrTooLong)
}

// A month's budget of 0 is no budget; the run's cap still applies. An endpoint
// that costs nothing is capped by tokens.
func TestNoMonthBudget(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	tests := []struct {
		name   string
		price  budget.Price
		limits budget.Limits
	}{
		{"cost cap", unit, budget.Limits{RunCost: 1000}},
		{"free endpoint", budget.Price{Known: true}, budget.Limits{RunTokens: 1000}},
	}
	// Both count in one month, which already holds more than any budget would.
	earlier, err := newRun(t, store, entry("earlier"), unit, budget.Limits{RunTokens: wide}).Reserve(ctx, "describe", 1<<30, 0)
	require.NoError(t, err)
	require.NoError(t, earlier.Keep())
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			run := newRun(t, store, entry(tc.name), tc.price, tc.limits)
			hold, err := run.Reserve(ctx, "describe", 1000, 0)
			require.NoError(t, err)
			require.NoError(t, hold.Keep())
			_, err = run.Reserve(ctx, "describe", 1, 0)
			assert.Equal(t, budget.ScopeRun, scope(t, err))
		})
	}
}

func TestSettleReleaseKeep(t *testing.T) {
	store := newStore(t)
	run := newRun(t, store, entry("r"), unit, budget.Limits{RunTokens: wide})
	ctx := context.Background()
	reserve := func() *budget.Hold {
		h, err := run.Reserve(ctx, "describe", 100, 50)
		require.NoError(t, err)
		return h
	}
	settled, released, kept := reserve(), reserve(), reserve()
	assert.Equal(t, budget.Money(450), month(t, store, thisMonth()).Cost, "open holds count")
	assert.Equal(t, budget.Money(450), run.Spent().Cost)

	require.NoError(t, settled.Settle(unit.Of(20, 10), 2))
	require.NoError(t, released.Release())
	require.NoError(t, kept.Keep())
	// Later calls do nothing.
	for _, h := range []*budget.Hold{settled, released, kept} {
		require.NoError(t, h.Settle(unit.Of(1000, 1000), 9))
		require.NoError(t, h.Release())
		require.NoError(t, h.Keep())
	}

	got := month(t, store, thisMonth())
	assert.Equal(t, budget.Usage{Requests: 1, Photos: 2, InputTokens: 20 + 150, OutputTokens: 10, Cost: 180}, got)
	assert.Equal(t, budget.Amount{InputTokens: 120, OutputTokens: 60, Cost: 180}, run.Spent())
}

func TestUnknownPriceIsMarked(t *testing.T) {
	store := newStore(t)
	run := newRun(t, store, entry("r"), budget.Price{}, budget.Limits{MonthTokens: 100, RunTokens: wide})
	hold, err := run.Reserve(context.Background(), "describe", 30, 20)
	require.NoError(t, err)
	require.NoError(t, hold.Settle(budget.Amount{InputTokens: 30, OutputTokens: 5}, 1))
	got := month(t, store, thisMonth())
	assert.True(t, got.Unpriced)
	assert.Zero(t, got.Cost)
}

func TestUseAboveTheHoldRaisesTheInputBound(t *testing.T) {
	store := newStore(t)
	run := newRun(t, store, entry("r"), unit, budget.Limits{RunTokens: wide})
	ctx := context.Background()

	hold, err := run.Reserve(ctx, "describe", 100, 10)
	require.NoError(t, err)
	require.NoError(t, hold.Settle(unit.Of(200, 10), 1))
	assert.Equal(t, budget.Money(210), month(t, store, thisMonth()).Cost, "the real use is stored")

	next, err := run.Reserve(ctx, "describe", 100, 10)
	require.NoError(t, err)
	require.NoError(t, next.Keep())
	assert.Equal(t, budget.Money(210+260), month(t, store, thisMonth()).Cost)
}

func TestRunNeedsAnID(t *testing.T) {
	run := newRun(t, newStore(t), entry(""), unit, budget.Limits{RunTokens: wide})
	_, err := run.Reserve(context.Background(), "describe", 1, 1)
	assert.Error(t, err)
}

func TestMonthChange(t *testing.T) {
	store := newStore(t)
	run := newRun(t, store, entry("r"), unit, budget.Limits{MonthCost: 100, RunTokens: wide})
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.Local)
	budget.SetClock(run, func() time.Time { return now })
	ctx := context.Background()

	before, err := run.Reserve(ctx, "describe", 80, 0)
	require.NoError(t, err)
	now = now.Add(2 * time.Second)
	after, err := run.Reserve(ctx, "describe", 80, 0)
	require.NoError(t, err, "the new month has all its room")

	// A hold is settled in the month it was made in.
	require.NoError(t, before.Settle(unit.Of(50, 0), 1))
	require.NoError(t, after.Settle(unit.Of(70, 0), 1))
	assert.Equal(t, budget.Money(50), month(t, store, "2026-12").Cost)
	assert.Equal(t, budget.Money(70), month(t, store, "2027-01").Cost)
}

// A run that is closed with holds open, as by a crash, leaves them counted in full,
// also for the next start of the app.
func TestCrashCountsHoldsInFull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cullsnap.db")
	first := openStore(t, path)
	limits := budget.Limits{MonthCost: 100, RunTokens: wide}
	_, err := newRun(t, first, entry("before"), unit, limits).Reserve(context.Background(), "describe", 60, 10)
	require.NoError(t, err)
	require.NoError(t, first.Close())

	second := openStore(t, path)
	assert.Equal(t, budget.Money(70), month(t, second, thisMonth()).Cost)
	_, err = newRun(t, second, entry("after"), unit, limits).Reserve(context.Background(), "describe", 31, 0)
	assert.Equal(t, budget.ScopeMonth, scope(t, err))
}

func TestFailedSettleCountsInFull(t *testing.T) {
	store := newStore(t)
	run := newRun(t, store, entry("r"), unit, budget.Limits{RunTokens: wide})
	hold, err := run.Reserve(context.Background(), "describe", 60, 10)
	require.NoError(t, err)
	require.NoError(t, store.Close())
	assert.Error(t, hold.Settle(unit.Of(1, 1), 1))
	assert.Equal(t, budget.Money(70), run.Spent().Cost)
}

// A continued run is a new Run with the same id, and the cap holds for both.
func TestPauseAndContinueStayUnderTheCap(t *testing.T) {
	store := newStore(t)
	const limit = 1000
	ctx := context.Background()
	total := 0
	for range 4 {
		run := newRun(t, store, entry("r"), unit, budget.Limits{RunCost: limit})
		for range 3 {
			h, err := run.Reserve(ctx, "describe", 90, 10)
			if err != nil {
				assert.Equal(t, budget.ScopeRun, scope(t, err))
				continue
			}
			require.NoError(t, h.Keep())
			total += 100
		}
	}
	assert.Equal(t, limit, total)
}

type result struct {
	hold *budget.Hold
	err  error
}

func reserveLater(ctx context.Context, run *budget.Run, n int64) <-chan result {
	out := make(chan result, 1)
	go func() {
		h, err := run.Reserve(ctx, "describe", n, 0)
		out <- result{h, err}
	}()
	return out
}

func await(t *testing.T, c <-chan result) result {
	t.Helper()
	select {
	case r := <-c:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("Reserve did not return")
		return result{}
	}
}

func assertWaiting(t *testing.T, c <-chan result) {
	t.Helper()
	select {
	case r := <-c:
		t.Fatalf("Reserve returned while a hold was open: %v", r.err)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWaitingReserveWakes(t *testing.T) {
	ends := map[string]struct {
		end     func(*budget.Hold) error
		granted bool
	}{
		"settle":  {func(h *budget.Hold) error { return h.Settle(unit.Of(10, 0), 1) }, true},
		"release": {(*budget.Hold).Release, true},
		"keep":    {(*budget.Hold).Keep, false},
	}
	for name, tc := range ends {
		t.Run(name, func(t *testing.T) {
			run := newRun(t, newStore(t), entry("r"), unit, budget.Limits{RunCost: 100})
			ctx := context.Background()
			open, err := run.Reserve(ctx, "describe", 80, 0)
			require.NoError(t, err)

			waiting := reserveLater(ctx, run, 80)
			assertWaiting(t, waiting)
			require.NoError(t, tc.end(open))

			got := await(t, waiting)
			if tc.granted {
				require.NoError(t, got.err)
				assert.NotNil(t, got.hold)
			} else {
				assert.Equal(t, budget.ScopeRun, scope(t, got.err))
			}
		})
	}
}

func TestWaitingReserveEndsWithContext(t *testing.T) {
	run := newRun(t, newStore(t), entry("r"), unit, budget.Limits{RunCost: 100})
	_, err := run.Reserve(context.Background(), "describe", 80, 0)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	waiting := reserveLater(ctx, run, 80)
	assertWaiting(t, waiting)
	cancel()
	assert.ErrorIs(t, await(t, waiting).err, context.Canceled)

	// Nothing is reserved with a context that is already over.
	_, err = run.Reserve(ctx, "describe", 1, 0)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, budget.Money(80), run.Spent().Cost)
}

// Many waiters and holds that end right away: a lost wake-up would hang.
func TestNoLostWakeUps(t *testing.T) {
	run := newRun(t, newStore(t), entry("r"), unit, budget.Limits{RunCost: 100})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				h, err := run.Reserve(ctx, "describe", 100, 0) // room for one at a time
				if !assert.NoError(t, err) {
					return
				}
				assert.NoError(t, h.Release())
			}
		}()
	}
	wg.Wait()
}

// Two windows on one database file, 8 workers each: the rows add up to what the
// workers did, and never pass a limit.
func TestParallelRunsOverTwoStores(t *testing.T) {
	tests := []struct {
		name   string
		limits budget.Limits
	}{
		{"cost", budget.Limits{MonthCost: 1000, RunTokens: wide}},
		{"tokens", budget.Limits{MonthTokens: 1000, RunTokens: wide}},
		{"run cap", budget.Limits{MonthCost: 1000, RunCost: 300}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cullsnap.db")
			stores := []*storage.SQLiteStore{openStore(t, path), openStore(t, path)}
			runs := []*budget.Run{
				newRun(t, stores[0], entry("window-1"), unit, tc.limits),
				newRun(t, stores[1], entry("window-2"), unit, tc.limits),
			}

			var mu sync.Mutex
			model := make([]budget.Money, len(runs)) // cost and tokens alike
			granted := 0
			var wg sync.WaitGroup
			for i := range 16 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					window := i % len(runs)
					for range 50 {
						h, err := runs[window].Reserve(context.Background(), "describe", 5, 2)
						if err != nil {
							if !errors.Is(err, budget.ErrLimit) {
								t.Errorf("Reserve: %v", err)
								return
							}
							continue
						}
						var counted int64
						switch rand.IntN(3) {
						case 0:
							in, out := rand.Int64N(6), rand.Int64N(3)
							counted = in + out
							err = h.Settle(unit.Of(in, out), 1)
						case 1:
							err = h.Release()
						default:
							counted = 7
							err = h.Keep()
						}
						assert.NoError(t, err)
						mu.Lock()
						model[window] += budget.Money(counted)
						granted++
						mu.Unlock()

						u, err := stores[1-window].AIUsageOfMonth("openai-1", thisMonth())
						assert.NoError(t, err)
						assert.LessOrEqual(t, u.Cost, budget.Money(1000))
						assert.LessOrEqual(t, u.InputTokens+u.OutputTokens, int64(1000))
					}
				}()
			}
			wg.Wait()

			got := month(t, stores[0], thisMonth())
			total := model[0] + model[1]
			assert.Equal(t, total, got.Cost)
			assert.Equal(t, int64(total), got.InputTokens+got.OutputTokens)
			assert.Positive(t, granted)
			for i, run := range runs {
				assert.Equal(t, model[i], run.Spent().Cost)
				if tc.limits.RunCost != 0 {
					assert.LessOrEqual(t, model[i], tc.limits.RunCost)
				}
			}
		})
	}
}
