package app

import (
	"context"
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// The kinds of a source of AI. Their counts are never added to each other: only
// one of them costs money by the token.
const (
	usageKey   = "key"
	usageLocal = "local"
)

// ownModelName is what the window calls CullSnap's own model, as aiWords.ts does.
const ownModelName = "CullSnap’s model"

// usageEvery is the least time between two events about the use of AI.
const usageEvery = time.Second

// usageStageTest counts the connection test of a provider, which is no run.
const usageStageTest = "test"

// AIUsageLine is what one source of AI has used.
type AIUsageLine struct {
	Kind         string  `json:"kind"`     // "key" or "local"
	SourceID     string  `json:"sourceID"` // a provider's id, "" for CullSnap’s own
	Source       string  `json:"source"`   // "OpenAI", "CullSnap’s model"
	Model        string  `json:"model"`    // "" if unknown
	Requests     int64   `json:"requests"`
	Photos       int64   `json:"photos"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	TotalTokens  int64   `json:"totalTokens"` // the local engine tells only this
	CostUSD      float64 `json:"costUSD"`
	CostKnown    bool    `json:"costKnown"`
	// Free marks a provider on this computer or in the person’s network: it
	// costs nothing and has no budget.
	Free bool `json:"free"`
}

// AIBudget is what counts against a provider's limits this month, holds of
// requests that are still out included.
type AIBudget struct {
	SourceID    string  `json:"sourceID"`
	Source      string  `json:"source"`
	SpentUSD    float64 `json:"spentUSD"`
	LimitUSD    float64 `json:"limitUSD"` // 0 for none
	SpentTokens int64   `json:"spentTokens"`
	LimitTokens int64   `json:"limitTokens"`
}

// AIUsageRun is one run of a provider in one month.
type AIUsageRun struct {
	Ended int64 `json:"ended"` // Unix seconds of its last request
	AIUsageLine
}

// AIUsage is everything the window shows about the use of AI.
type AIUsage struct {
	Month   string        `json:"month"`
	Months  []string      `json:"months"` // those with any use, newest first
	Lines   []AIUsageLine `json:"lines"`
	Budgets []AIBudget    `json:"budgets"` // of the current month only
	Runs    []AIUsageRun  `json:"runs"`    // newest first
	Running *AIUsageLine  `json:"running,omitempty"`
	LastRun *AIUsageLine  `json:"lastRun,omitempty"`
}

// usageSource is one thing that counts what AI uses. A new kind of AI adds one
// and changes nothing that shows the counts.
type usageSource interface {
	usage(month string) ([]AIUsageLine, error)
	months() ([]string, error)
}

func (a *App) usageSources() []usageSource {
	return []usageSource{ledgerUsage{a.store, a.runningPaidRuns}, localUsage{a.store}}
}

// ledgerUsage counts what providers with the person's own key were asked.
type ledgerUsage struct {
	store   *storage.SQLiteStore
	running func() []string // the ids of the paid runs at work
}

func (u ledgerUsage) usage(month string) ([]AIUsageLine, error) {
	rows, err := u.store.AIUsageRows(month, month)
	if err != nil {
		return nil, err
	}
	countHeld(rows, u.running())
	return sumRows(rows, func(r *budget.UsageRow) string { return r.ProviderID + "\x00" + r.Model }), nil
}

func (u ledgerUsage) months() ([]string, error) {
	rows, err := u.store.AIUsageRows("0000-00", "9999-99")
	if err != nil {
		return nil, err
	}
	months := make([]string, 0, len(rows))
	for i := range rows {
		months = append(months, rows[i].Month)
	}
	return months, nil
}

// localUsage counts what the engine on this computer was asked.
type localUsage struct{ store *storage.SQLiteStore }

func (u localUsage) usage(month string) ([]AIUsageLine, error) {
	rows, err := u.store.TokenUsageOfMonth(month)
	if err != nil {
		return nil, err
	}
	lines := make([]AIUsageLine, 0, len(rows))
	for _, r := range rows {
		// Recorded as "backend/model".
		_, model, found := strings.Cut(r.Provider, "/")
		if !found {
			model = r.Provider
		}
		in, out := int64(r.TotalInput), int64(r.TotalOutput)
		line := AIUsageLine{
			Kind: usageLocal, Source: ownModelName, Model: model,
			// A record is of a step of a run, so requests are not known.
			Photos:      int64(r.TotalPhotos),
			TotalTokens: in + out, CostKnown: true,
		}
		if in > 0 {
			line.InputTokens, line.OutputTokens = in, out
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func (u localUsage) months() ([]string, error) { return u.store.TokenUsageMonths() }

// countHeld adds what is still held for runs that are over: requests that were
// cut off, by a stop or a crash, and may have been billed. The budget counts
// them as spent, so the use shown must not be less. A run at work keeps them
// apart, because they are the worst case of requests that are still out.
//
// A run that was paused and continued keeps its ledger id, so what the pause
// cut off is left out again until the run ends. The ledger does not tell those
// holds from the ones of requests in flight. The budget counts both all along.
//
// The held tokens are not split into input and output, so they are added to the
// total alone.
func countHeld(rows []budget.UsageRow, running []string) {
	for i := range rows {
		if slices.Contains(running, rows[i].RunID) {
			rows[i].ReservedCost, rows[i].ReservedTokens = 0, 0
		}
	}
}

// sumRows adds up the rows that have the same key, in the order of the first.
func sumRows(rows []budget.UsageRow, key func(*budget.UsageRow) string) []AIUsageLine {
	at := map[string]int{}
	var lines []AIUsageLine
	for i := range rows {
		r := &rows[i]
		k := key(r)
		n, ok := at[k]
		if !ok {
			n = len(lines)
			at[k] = n
			lines = append(lines, AIUsageLine{
				Kind: usageKey, SourceID: r.ProviderID, Source: r.ProviderName, Model: r.Model, CostKnown: true,
			})
		}
		line := &lines[n]
		line.Requests += r.Requests
		line.Photos += r.Photos
		line.InputTokens += r.InputTokens
		line.OutputTokens += r.OutputTokens
		line.TotalTokens += r.InputTokens + r.OutputTokens + r.ReservedTokens
		line.CostUSD += usd(r.Cost + r.ReservedCost)
		// An unknown price leaves the cost too low, but only if something was billed.
		if !r.Priced && (r.Requests > 0 || r.ReservedTokens > 0) {
			line.CostKnown = false
		}
	}
	return lines
}

// runsOf lists the runs among rows, newest first.
func runsOf(rows []budget.UsageRow) (runs []AIUsageRun, ids []string) {
	byRun := map[string][]budget.UsageRow{}
	ended := map[string]int64{}
	for i := range rows {
		r := &rows[i]
		if r.Stage == usageStageTest {
			continue
		}
		byRun[r.RunID] = append(byRun[r.RunID], *r)
		ended[r.RunID] = max(ended[r.RunID], r.UpdatedAt)
	}
	ids = slices.SortedFunc(maps.Keys(byRun), func(x, y string) int {
		if ended[x] != ended[y] {
			return int(ended[y] - ended[x])
		}
		return strings.Compare(x, y)
	})
	for _, id := range ids {
		for _, line := range sumRows(byRun[id], func(r *budget.UsageRow) string { return r.RunID }) {
			runs = append(runs, AIUsageRun{Ended: ended[id], AIUsageLine: line})
		}
	}
	return runs, ids
}

// GetAIUsage returns what AI was used for in a month written as "2026-12", or in
// the current one for "".
func (a *App) GetAIUsage(month string) (AIUsage, error) {
	current := time.Now().Format("2006-01")
	if month == "" {
		month = current
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		return AIUsage{}, fmt.Errorf("not a month %q: %w", month, err)
	}
	out := AIUsage{Month: month, Months: []string{current}, Lines: []AIUsageLine{}, Budgets: []AIBudget{}, Runs: []AIUsageRun{}}
	for _, source := range a.usageSources() {
		lines, err := source.usage(month)
		if err != nil {
			return AIUsage{}, fmt.Errorf("failed to count the use of AI: %w", err)
		}
		out.Lines = append(out.Lines, lines...)
		months, err := source.months()
		if err != nil {
			return AIUsage{}, fmt.Errorf("failed to list the months with AI use: %w", err)
		}
		out.Months = append(out.Months, months...)
	}
	slices.Sort(out.Months)
	out.Months = slices.Compact(out.Months)
	slices.Reverse(out.Months)

	rows, err := a.store.AIUsageRows(month, month)
	if err != nil {
		return AIUsage{}, fmt.Errorf("failed to list the runs: %w", err)
	}
	running := a.runningPaidRuns()
	countHeld(rows, running)
	runs, ids := runsOf(rows)
	free, err := a.freeProviders()
	if err != nil {
		return AIUsage{}, err
	}
	// The address is the provider's current one, so use that was paid for, before
	// an address moved here, keeps its figures.
	isFree := func(line *AIUsageLine) bool {
		return line.Kind == usageKey && free[line.SourceID] && line.CostKnown && line.CostUSD == 0
	}
	for i := range runs {
		runs[i].Free = isFree(&runs[i].AIUsageLine)
	}
	for i := range out.Lines {
		out.Lines[i].Free = isFree(&out.Lines[i])
	}
	out.Runs = append(out.Runs, runs...)
	if month != current {
		return out, nil
	}
	for i, id := range ids {
		line := runs[i].AIUsageLine
		switch {
		case slices.Contains(running, id):
			out.Running = &line
		case out.LastRun == nil:
			out.LastRun = &line
		}
	}
	if err := a.addBudgets(&out, free); err != nil {
		return AIUsage{}, err
	}
	return out, nil
}

// freeProviders returns the ids of the providers that cost nothing.
func (a *App) freeProviders() (map[string]bool, error) {
	providers, err := a.store.ListAIProviders()
	if err != nil {
		return nil, fmt.Errorf("failed to read the AI providers: %w", err)
	}
	free := map[string]bool{}
	for i := range providers {
		if profile, err := profileOf(&providers[i]); err == nil && addressOf(&providers[i], profile).Local() {
			free[providers[i].ID] = true
		}
	}
	return free, nil
}

func (a *App) addBudgets(out *AIUsage, free map[string]bool) error {
	providers, err := a.store.ListAIProviders()
	if err != nil {
		return fmt.Errorf("failed to read the AI providers: %w", err)
	}
	for i := range providers {
		p := &providers[i]
		if free[p.ID] || p.LimitCost == 0 && p.LimitTokens == 0 {
			continue
		}
		used, err := a.store.AIUsageOfMonth(p.ID, out.Month)
		if err != nil {
			return fmt.Errorf("failed to read a budget: %w", err)
		}
		out.Budgets = append(out.Budgets, AIBudget{
			SourceID: p.ID, Source: p.Name,
			SpentUSD: usd(used.Cost), LimitUSD: usd(p.LimitCost),
			SpentTokens: used.InputTokens + used.OutputTokens, LimitTokens: p.LimitTokens,
		})
	}
	return nil
}

// usageNotifier tells the window about the use of AI, at most once in usageEvery.
type usageNotifier struct {
	mu      sync.Mutex
	pending bool
	sent    time.Time
}

// usageChanged sends "ai:usage" now, or as soon as the last one is old enough.
// The last change is never lost: it is read when the event is sent.
func (a *App) usageChanged() {
	n := &a.usageNews
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending {
		return
	}
	wait := time.Until(n.sent.Add(usageEvery))
	n.pending = a.runInBackground("AI use report", func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		n.mu.Lock()
		n.pending, n.sent = false, time.Now()
		n.mu.Unlock()
		usage, err := a.GetAIUsage("")
		if err != nil {
			logger.Log.Warn("app: failed to report the use of AI", "error", err)
			return
		}
		a.emit("ai:usage", usage)
	}, nil)
}

// countingLedger is the record of what providers were asked, which tells the
// window whenever it changes.
type countingLedger struct {
	*storage.SQLiteStore
	changed func()
}

// ReserveAIUsage implements budget.Ledger.
func (l countingLedger) ReserveAIUsage(e budget.Entry, hold budget.Amount, limits budget.Limits) (bool, error) {
	ok, err := l.SQLiteStore.ReserveAIUsage(e, hold, limits)
	if ok {
		l.changed()
	}
	return ok, err
}

// SettleAIUsage implements budget.Ledger.
func (l countingLedger) SettleAIUsage(e budget.Entry, hold, actual budget.Amount, requests, photos int) error {
	err := l.SQLiteStore.SettleAIUsage(e, hold, actual, requests, photos)
	l.changed()
	return err
}

func (a *App) ledger() countingLedger {
	return countingLedger{SQLiteStore: a.store, changed: a.usageChanged}
}
