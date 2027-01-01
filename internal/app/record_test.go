package app

import (
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// column returns the first column of a query of the app's database.
func column(t *testing.T, a *App, query string) []string {
	t.Helper()
	path, ok := testDBPaths.Load(a.store)
	require.True(t, ok)
	db, err := sql.Open("sqlite", path.(string))
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	rows, err := db.Query(query)
	require.NoError(t, err)
	var got []string
	for rows.Next() {
		var value string
		require.NoError(t, rows.Scan(&value))
		got = append(got, value)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	return got
}

// A paid run is the work of two makers: the models of this computer score, and
// the provider describes and compares as part of that.
func TestAnalysisRecordsItsRuns(t *testing.T) {
	f := newCloudApp(t, 3)
	f.samePerson()
	est := f.estimate(scopeMissing)
	require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
	f.wait()

	assert.Subset(t, column(t, f.a, `SELECT r.kind || ' ' || s.kind || ' ' || r.outcome || ' ' || r.photos
		FROM ai_runs r JOIN ai_sources s ON s.id = r.source_id WHERE r.kind <> 'people'`),
		[]string{"score own done 3", "describe provider done 3", "rank provider done 2"})
	// The provider's runs belong to a scoring run and to the run that money is
	// counted under.
	assert.Equal(t, []string{"describe", "rank"}, column(t, f.a, `SELECT r.kind FROM ai_runs r
		JOIN ai_runs first ON first.id = r.part_of AND first.kind = 'score'
		WHERE r.ledger_run IN (SELECT run_id FROM ai_usage) ORDER BY r.kind`))
	assert.Equal(t, []string{"OpenAI"}, column(t, f.a, `SELECT DISTINCT s.sends_to FROM photo_history h
		JOIN ai_sources s ON s.id = h.source_id WHERE h.action = 'described'`))
	assert.Equal(t, []string{"3"}, column(t, f.a, `SELECT COUNT(DISTINCT photo_id) FROM photo_history h
		JOIN ai_sources s ON s.id = h.source_id WHERE h.action = 'scored' AND s.kind = 'own'`))
}

func TestAStoppedRunAndARunAtItsLimitSaySo(t *testing.T) {
	const ends = `SELECT outcome FROM ai_runs WHERE kind = 'describe' ORDER BY id DESC LIMIT 1`

	t.Run("stopped", func(t *testing.T) {
		f := newCloudApp(t, 6)
		require.NoError(t, f.a.RunAIAnalysis(f.folder))
		f.wait()
		f.server.Default(llmtest.Delay(30*time.Millisecond, llmtest.Answer(goodAnswer)))
		require.NoError(t, f.a.StartCloudRun(f.estimate(scopeMissing).ID, CloudRunOptions{}))
		require.Eventually(t, func() bool { return f.sent() >= 1 }, time.Minute, time.Millisecond)
		list := f.a.GetJobs()
		f.a.StopJob(list[len(list)-1].ID)
		f.wait()

		assert.Equal(t, []string{"stopped"}, column(t, f.a, ends))
		// The request that was cut off counts against the budget, and the use
		// shown is no less than what counts.
		usage, err := f.a.GetAIUsage("")
		require.NoError(t, err)
		require.Len(t, usage.Budgets, 1)
		var cost float64
		var tokens int64
		for _, line := range usage.Lines {
			cost, tokens = cost+line.CostUSD, tokens+line.TotalTokens
		}
		assert.Positive(t, cost)
		assert.InDelta(t, usage.Budgets[0].SpentUSD, cost, 1e-9)
		assert.Equal(t, usage.Budgets[0].SpentTokens, tokens)
		require.NotNil(t, usage.LastRun)
		assert.Positive(t, usage.LastRun.CostUSD)
		// The list of earlier work says the same of the stopped run.
		runs, err := f.a.GetAIRuns(0)
		require.NoError(t, err)
		var stopped []RunLine
		for _, run := range runs {
			if run.Outcome == "stopped" {
				stopped = append(stopped, run)
			}
		}
		require.Len(t, stopped, 1)
		assert.InDelta(t, usage.LastRun.CostUSD, stopped[0].CostUSD, 1e-9)
		assert.Equal(t, usage.LastRun.TotalTokens, stopped[0].Tokens)
		held := column(t, f.a, `SELECT SUM(reserved_tokens) FROM ai_usage`)
		assert.NotEqual(t, []string{"0"}, held, "the test did not cut a request off")
	})

	t.Run("limit", func(t *testing.T) {
		f := newCloudApp(t, 3)
		require.NoError(t, f.a.RunAIAnalysis(f.folder))
		f.wait()
		f.server.Default(llmtest.Delay(50*time.Millisecond, llmtest.Complete(llmtest.Completion{
			Text: goodAnswer, PromptTokens: 200_000, CompletionTokens: 10,
		})))
		est := f.estimate(scopeMissing)
		f.a.cloudAI.newGate = func(int) *llm.Gate { return llm.NewGate(1) }
		require.NoError(t, f.a.StartCloudRun(est.ID, CloudRunOptions{}))
		require.Eventually(t, func() bool { return f.sent() >= 1 }, time.Minute, time.Millisecond)
		limit := 0.01
		_, err := f.a.SaveAIProvider(AIProviderInput{ID: f.id, Profile: "openai", Model: "gpt-6-luna", LimitUSD: &limit})
		require.NoError(t, err)
		f.wait()

		assert.Equal(t, []string{"limit"}, column(t, f.a, ends))
	})
}

// change runs a statement on the app's database, to make it look as an older
// version left it.
func change(t *testing.T, a *App, statement string, args ...any) {
	t.Helper()
	path, ok := testDBPaths.Load(a.store)
	require.True(t, ok)
	db, err := sql.Open("sqlite", path.(string))
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	_, err = db.Exec(statement, args...)
	require.NoError(t, err)
}
