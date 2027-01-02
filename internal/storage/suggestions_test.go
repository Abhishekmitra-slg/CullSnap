package storage

import (
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var wideLimits = suggest.Limits{PerRun: 100, PerDay: 100}

func turn(t *testing.T, s *SQLiteStore, agent string) trace.By {
	t.Helper()
	by, err := s.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindAssistant, Ref: agent, Name: agent}, Kind: trace.RunTurn, Dir: recordFolder,
	})
	require.NoError(t, err)
	return by
}

func suggestion(path string, flag Flag, stars, shot int) suggest.Mark {
	return suggest.Mark{Path: path, Flag: string(flag), Stars: stars, Shot: shot, Size: 1, Modified: 2, Reason: "sharp"}
}

func propose(t *testing.T, s *SQLiteStore, by trace.By, marks ...suggest.Mark) {
	t.Helper()
	_, _, err := s.AddSuggestions(by, recordFolder, marks, wideLimits)
	require.NoError(t, err)
}

func rowsOf(t *testing.T, s *SQLiteStore, by trace.By) []suggest.Suggestion {
	t.Helper()
	rows, err := s.SuggestionsOfRun(by.Run())
	require.NoError(t, err)
	return rows
}

func TestSuggestingChangesNoMark(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	require.NoError(t, s.SetFlags(actor(s), []string{recordPhoto}, recordFolder, FlagPick))
	last := lastLine(t, s)

	waiting, unchanged, err := s.AddSuggestions(claude, recordFolder, []suggest.Mark{
		suggestion(recordPhoto, FlagReject, 4, 0),
		// A pair of two files is one photo, and one file of it is marked so already.
		suggestion("/shoot/b.jpg", FlagNone, 2, 1),
		suggestion("/shoot/b.cr3", FlagNone, -1, 1),
		suggestion("/shoot/c.jpg", "", 0, 2),
	}, wideLimits)
	require.NoError(t, err)
	assert.Equal(t, 2, waiting)
	assert.Equal(t, 1, unchanged)
	assert.Empty(t, history(t, s, last), "lines are written when the turn is over")

	rows := rowsOf(t, s, claude)
	require.Len(t, rows, 2)
	assert.Equal(t, suggest.Suggestion{
		Run: claude.Run(), Path: recordPhoto, SetFlag: true, SetStars: true, FlagFrom: "pick", FlagTo: "reject",
		StarsTo: 4, Size: 1, Modified: 2, Reason: "sharp", State: suggest.Open, Flag: "pick",
	}, rows[0])
	flag, _ := makers(t, s, recordPhoto)
	assert.Equal(t, "person", flag)

	// Naming the file again with what it has takes the suggestion back.
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, 0, 0))
	assert.Len(t, rowsOf(t, s, claude), 1)
}

func TestSettleWritesOneLineAPhoto(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	last := lastLine(t, s)
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0))
	propose(t, s, claude, suggestion(recordPhoto, FlagReject, 3, 0))

	require.NoError(t, s.SettleSuggestions(claude.Run()))
	require.NoError(t, s.SettleSuggestions(claude.Run()))
	assert.Len(t, history(t, s, last), 1)
	var action, value string
	require.NoError(t, s.db.QueryRow(`SELECT action, value FROM photo_history ORDER BY id DESC LIMIT 1`).Scan(&action, &value))
	assert.Equal(t, "suggested", action)
	assert.Equal(t, "flag=reject stars=3", value)
}

func TestSuggestionsGiveWayOnlyToTheSameMaker(t *testing.T) {
	s := newTestStore(t)
	first, other, later := turn(t, s, "claude"), turn(t, s, "codex"), turn(t, s, "claude")
	propose(t, s, first, suggestion(recordPhoto, FlagPick, -1, 0))
	propose(t, s, other, suggestion(recordPhoto, FlagReject, -1, 0))
	propose(t, s, later, suggestion(recordPhoto, "", 5, 0))

	assert.Equal(t, suggest.Replaced, rowsOf(t, s, first)[0].State)
	assert.Equal(t, suggest.Open, rowsOf(t, s, other)[0].State)
	mine, err := s.SuggestionsOfMaker(trace.KindAssistant, "claude", recordFolder)
	require.NoError(t, err)
	require.Len(t, mine, 2)
	assert.Equal(t, later.Run(), mine[0].Run, "the newest first")
	open, err := s.OpenSuggestionRuns(recordFolder)
	require.NoError(t, err)
	assert.Equal(t, []int64{later.Run(), other.Run()}, open)
}

func TestSuggestionLimitsRefuseTheWholeCall(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	two := []suggest.Mark{suggestion(recordPhoto, FlagPick, -1, 0), suggestion(recordOther, FlagPick, -1, 1)}

	_, _, err := s.AddSuggestions(claude, recordFolder, two, suggest.Limits{PerRun: 1, PerDay: 100})
	require.ErrorIs(t, err, suggest.ErrTooMany)
	assert.Empty(t, rowsOf(t, s, claude))

	propose(t, s, claude, two[0])
	_, _, err = s.AddSuggestions(turn(t, s, "claude"), recordFolder, two, suggest.Limits{PerRun: 100, PerDay: 2})
	require.ErrorIs(t, err, suggest.ErrTooMany, "a new turn does not start the day again")
	_, _, err = s.AddSuggestions(turn(t, s, "codex"), recordFolder, two, suggest.Limits{PerRun: 100, PerDay: 2})
	require.NoError(t, err)
}

func TestApplyingASuggestion(t *testing.T) {
	apply := func(run int64) MarkChange {
		return MarkChange{
			Path: recordPhoto, SetFlag: true, FlagFrom: "none", FlagTo: "pick",
			SetStars: true, StarsTo: 4, Proposal: run,
		}
	}
	tests := []struct {
		name      string
		change    func(run int64) MarkChange
		wantMaker string
		wantState string
	}{
		{"as suggested", apply, "assistant", suggest.Applied},
		{"one of the two", func(run int64) MarkChange {
			c := apply(run)
			c.SetStars = false
			return c
		}, "assistant", suggest.Applied},
		{"something else is the person's own", func(run int64) MarkChange {
			c := apply(run)
			c.StarsTo = 5
			return c
		}, "person", suggest.Open},
		{"a run that never suggested it", func(run int64) MarkChange { return apply(run + 100) }, "person", suggest.Open},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestStore(t)
			claude := turn(t, s, "claude")
			propose(t, s, claude, suggestion(recordPhoto, FlagPick, 4, 0))

			left, err := s.ChangeMarks(actor(s), recordFolder, []MarkChange{tt.change(claude.Run())})
			require.NoError(t, err)
			assert.Empty(t, left)
			flag, _ := makers(t, s, recordPhoto)
			assert.Equal(t, tt.wantMaker, flag)
			assert.Equal(t, tt.wantState, rowsOf(t, s, claude)[0].State)

			var answers, approved int
			require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM photo_history WHERE action = 'flag'
				AND answers = (SELECT id FROM photo_history WHERE action = 'suggested')`).Scan(&answers))
			require.NoError(t, s.db.QueryRow(`SELECT approved FROM selections WHERE path = ?`, recordPhoto).Scan(&approved))
			matched := tt.wantMaker == "assistant"
			assert.Equal(t, matched, answers == 1)
			assert.Equal(t, matched, approved == 1)
		})
	}
}

func TestAnApprovedSuggestionCountsAsThePersons(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0))
	_, err := s.ChangeMarks(actor(s), recordFolder, []MarkChange{
		{Path: recordPhoto, SetFlag: true, FlagFrom: "none", FlagTo: "pick", Proposal: claude.Run()},
	})
	require.NoError(t, err)
	propose(t, s, claude, suggestion(recordPhoto, FlagReject, -1, 0))
	assert.False(t, rowsOf(t, s, claude)[0].FlagOwn, "the person agreed to the mark")

	require.NoError(t, s.SetFlags(turn(t, s, "codex"), []string{recordOther}, recordFolder, FlagPick))
	propose(t, s, claude, suggestion(recordOther, FlagReject, -1, 0))
	rows := rowsOf(t, s, claude)
	require.Len(t, rows, 2)
	assert.True(t, rows[1].FlagOwn, "an assistant set it by itself")
}

func TestChoosingAndDismissing(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0), suggestion(recordOther, FlagPick, -1, 1))

	require.Error(t, s.ChooseSuggestions(claude.Run(), []string{recordPhoto}, "maybe"))
	require.NoError(t, s.ChooseSuggestions(claude.Run(), []string{recordPhoto}, suggest.ChoiceLeftOut))
	assert.Equal(t, suggest.ChoiceLeftOut, rowsOf(t, s, claude)[0].Choice)

	require.NoError(t, s.DismissSuggestions(actor(s), claude.Run()))
	for _, row := range rowsOf(t, s, claude) {
		assert.Equal(t, suggest.Dismissed, row.State)
	}
	var answered int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM photo_history d JOIN photo_history p ON p.id = d.answers
		WHERE d.action = 'dismissed' AND p.action = 'suggested'`).Scan(&answered))
	assert.Equal(t, 2, answered)
}

func TestOldSuggestionsAreDropped(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0), suggestion(recordOther, FlagPick, -1, 1))
	_, err := s.db.Exec(`UPDATE agent_suggestions SET at = at - ? WHERE path = ?`, int64(openSuggestionsKept.Seconds())+60, recordPhoto)
	require.NoError(t, err)

	require.NoError(t, s.SettleSuggestions(claude.Run()))
	rows := rowsOf(t, s, claude)
	require.Len(t, rows, 1)
	assert.Equal(t, recordOther, rows[0].Path)
}

func clearRecord(t *testing.T, s *SQLiteStore) {
	t.Helper()
	person := actor(s) // it locks the store, as the transaction does
	require.NoError(t, s.inTransaction(func(tx *sql.Tx) error { return trace.Clear(tx, person) }))
}

func suggestedLines(t *testing.T, s *SQLiteStore) (count int) {
	t.Helper()
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM photo_history WHERE action = 'suggested'`).Scan(&count))
	return count
}

func TestOnlyThePersonAppliesASuggestion(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0))
	upkeep, err := s.CullSnap()
	require.NoError(t, err)
	change := MarkChange{Path: recordPhoto, SetFlag: true, FlagFrom: "none", FlagTo: "pick", Proposal: claude.Run()}

	for _, by := range []trace.By{claude, upkeep} {
		_, err = s.ChangeMarks(by, recordFolder, []MarkChange{change})
		require.ErrorIs(t, err, errNotThePerson)
	}
	selected, err := s.GetSelections(recordFolder)
	require.NoError(t, err)
	assert.Empty(t, selected)
	assert.Equal(t, suggest.Open, rowsOf(t, s, claude)[0].State)
}

func TestAChangeOfNothingAppliesNothing(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, 4, 0))
	_, err := s.ChangeMarks(actor(s), recordFolder, []MarkChange{{Path: recordPhoto, Proposal: claude.Run()}})
	require.NoError(t, err)
	assert.Equal(t, suggest.Open, rowsOf(t, s, claude)[0].State)
}

// A program must not be able to push the person's history out of the record.
func TestTheDaysLimitIsNotGivenBack(t *testing.T) {
	const most = 5
	limits := suggest.Limits{PerRun: most, PerDay: most}
	tests := map[string]func(t *testing.T, s *SQLiteStore, by trace.By, i int){
		"naming a photo again after its line was written": func(*testing.T, *SQLiteStore, trace.By, int) {},
		"taking a suggestion back": func(t *testing.T, s *SQLiteStore, by trace.By, _ int) {
			propose(t, s, by, suggestion(recordPhoto, FlagNone, -1, 0))
		},
		"dismissing and clearing the record": func(t *testing.T, s *SQLiteStore, by trace.By, _ int) {
			require.NoError(t, s.DismissSuggestions(actor(s), by.Run()))
			clearRecord(t, s)
		},
	}
	for name, after := range tests {
		t.Run(name, func(t *testing.T) {
			s := newTestStore(t)
			claude := turn(t, s, "claude")
			stored := 0
			for i := range 4 * most {
				_, _, err := s.AddSuggestions(claude, recordFolder, []suggest.Mark{suggestion(recordPhoto, FlagPick, 1+i%5, 0)}, limits)
				if err != nil {
					require.ErrorIs(t, err, suggest.ErrTooMany)
					break
				}
				stored++
				require.NoError(t, s.SettleSuggestions(claude.Run()))
				after(t, s, claude, i)
			}
			assert.Equal(t, most, stored)
			assert.LessOrEqual(t, suggestedLines(t, s), most)
		})
	}
}

func TestClearingKeepsTodaysCalls(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	for _, age := range []time.Duration{0, 48 * time.Hour} {
		_, err := s.db.Exec(`INSERT INTO agent_actions (run_id, at, action, decision) VALUES (?, ?, 'marks.set', 'run')`,
			claude.Run(), time.Now().Add(-age).Unix())
		require.NoError(t, err)
	}
	clearRecord(t, s)
	var left int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM agent_actions`).Scan(&left))
	assert.Equal(t, 1, left)
}

// A day's limits are counted by maker, so today's calls must keep theirs.
func TestClearingKeepsWhoMadeTodaysCalls(t *testing.T) {
	s := newTestStore(t)
	program, err := s.StartRun(trace.NewRun{
		Source: trace.Source{Kind: trace.KindConnection, Ref: "script"}, Kind: trace.RunConnection, Dir: recordFolder,
	})
	require.NoError(t, err)
	require.NoError(t, s.EndRun(program, trace.OutcomeDone, 0))
	_, err = s.db.Exec(`INSERT INTO agent_actions (run_id, at, action, decision) VALUES (?, ?, 'marks.set', 'run')`,
		program.Run(), time.Now().Unix())
	require.NoError(t, err)

	clearRecord(t, s)
	var calls int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM agent_actions a JOIN ai_runs r ON r.id = a.run_id
		JOIN ai_sources m ON m.id = r.source_id WHERE m.kind = 'connection' AND m.ref = 'script'`).Scan(&calls))
	assert.Equal(t, 1, calls)
}

func TestSuggestingAfterTheRecordWasCleared(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	clearRecord(t, s)
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, -1, 0))
	runs, err := s.OpenSuggestionRuns(recordFolder)
	require.NoError(t, err)
	assert.Equal(t, []int64{claude.Run()}, runs)
}

func TestNamingAPhotoAsItIsTakesBackOlderTurns(t *testing.T) {
	s := newTestStore(t)
	first, later := turn(t, s, "claude"), turn(t, s, "claude")
	propose(t, s, first, suggestion(recordPhoto, FlagReject, -1, 0))
	propose(t, s, later, suggestion(recordPhoto, FlagNone, -1, 0))
	assert.Equal(t, suggest.Replaced, rowsOf(t, s, first)[0].State)
}

func TestOnlyARunningTurnOfTheFolderSuggests(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	marks := []suggest.Mark{suggestion(recordPhoto, FlagPick, -1, 0)}

	_, _, err := s.AddSuggestions(claude, "/another", marks, wideLimits)
	require.ErrorIs(t, err, suggest.ErrRunOver)
	require.NoError(t, s.EndRun(claude, trace.OutcomeDone, 0))
	_, _, err = s.AddSuggestions(claude, recordFolder, marks, wideLimits)
	require.ErrorIs(t, err, suggest.ErrRunOver)
	assert.Empty(t, rowsOf(t, s, claude))
}

func TestANewerMarkTakesBackWhatWasAccepted(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	propose(t, s, claude, suggestion(recordPhoto, FlagPick, 4, 1))
	require.NoError(t, s.ChooseSuggestions(claude.Run(), []string{recordPhoto}, suggest.ChoiceAccepted))
	require.NoError(t, s.SaveRatings(actor(s), []string{recordPhoto}, 2))
	assert.Equal(t, suggest.ChoiceNone, rowsOf(t, s, claude)[0].Choice)

	require.NoError(t, s.ChooseSuggestions(claude.Run(), []string{recordPhoto}, suggest.ChoiceLeftOut))
	require.NoError(t, s.SaveRatings(actor(s), []string{recordPhoto}, 3))
	assert.Equal(t, suggest.ChoiceLeftOut, rowsOf(t, s, claude)[0].Choice, "what was left out stays so")
}
