package app

import (
	"cullsnap/internal/jobs"
	"cullsnap/internal/storage"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What the window shows: providers and the engine of this computer each on their
// own, the last run, the budgets, and an event while it changes.
func TestAIUsage(t *testing.T) {
	f := newCloudApp(t, 2)
	require.NoError(t, f.a.RunAIAnalysis(f.folder))
	f.wait()
	require.Equal(t, jobs.Done, f.run(scopeMissing).State)
	require.NoError(t, f.a.store.RecordTokenUsage(storage.TokenUsageRow{
		Provider: "llamacpp/gemma-4-e4b-it", Stage: "stage4", TokensOutput: 700, PhotoCount: 3,
	}))

	usage, err := f.a.GetAIUsage("")
	require.NoError(t, err)
	month := time.Now().Format("2006-01")
	assert.Equal(t, month, usage.Month)
	assert.Equal(t, []string{month}, usage.Months)
	require.Len(t, usage.Lines, 2)

	paid, local := usage.Lines[0], usage.Lines[1]
	assert.Equal(t, usageKey, paid.Kind)
	assert.Equal(t, f.id, paid.SourceID)
	assert.Equal(t, int64(3), paid.Requests, "two photos and the connection test")
	assert.Equal(t, int64(2), paid.Photos)
	assert.Equal(t, paid.InputTokens+paid.OutputTokens, paid.TotalTokens)
	assert.Positive(t, paid.CostUSD)
	assert.True(t, paid.CostKnown)
	assert.Equal(t, AIUsageLine{
		Kind: usageLocal, Source: "This computer", Model: "gemma-4-e4b-it",
		Requests: 1, Photos: 3, TotalTokens: 700, CostKnown: true,
	}, local)

	require.Len(t, usage.Runs, 1, "the connection test is no run")
	require.NotNil(t, usage.LastRun)
	assert.Equal(t, int64(2), usage.LastRun.Requests)
	assert.Nil(t, usage.Running)
	require.Len(t, usage.Budgets, 1)
	assert.InDelta(t, paid.CostUSD, usage.Budgets[0].SpentUSD, 1e-9)
	assert.Positive(t, usage.Budgets[0].LimitUSD)

	require.Eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, event := range f.events {
			if strings.HasPrefix(event, "ai:usage ") {
				return true
			}
		}
		return false
	}, time.Minute, time.Millisecond)

	// Another month has none of it, and no budgets, which are of this month.
	before, err := f.a.GetAIUsage("2000-01")
	require.NoError(t, err)
	assert.Empty(t, before.Lines)
	assert.Empty(t, before.Budgets)
	assert.Nil(t, before.LastRun)

	_, err = f.a.GetAIUsage("last month")
	assert.Error(t, err)

	// "Clear AI data" takes the counts of this computer, never what was paid.
	require.NoError(t, f.a.ClearAllVLMData())
	usage, err = f.a.GetAIUsage("")
	require.NoError(t, err)
	require.Len(t, usage.Lines, 1)
	assert.Equal(t, usageKey, usage.Lines[0].Kind)
}

// The window learns that a run is over, and of budgets that were changed: no
// request follows either, which would tell it.
func TestAIUsageIsReportedAfterTheLastRequest(t *testing.T) {
	f := newCloudApp(t, 1)
	reported := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := 0
		for _, event := range f.events {
			if strings.HasPrefix(event, "ai:usage ") {
				n++
			}
		}
		return n
	}
	// Waits for the report of what was done, and gives the next one its turn.
	next := func(since int) int {
		require.Eventually(t, func() bool { return reported() > since }, time.Minute, time.Millisecond)
		time.Sleep(usageEvery)
		return reported()
	}
	n := next(0) // from setting the provider up

	run := &cloudRun{ticket: &cloudTicket{id: "run"}}
	job := f.a.jobs.Start(jobAnalysis, f.folder, unitPhotos, nil)
	f.a.registerCloudRun(run, func() {})
	f.a.endCloudRun(run, job)
	n = next(n)

	require.NoError(t, f.a.RemoveAIProvider(f.id))
	next(n)
}
