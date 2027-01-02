package storage

import (
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	unmarkedPhoto = "/shoot/unmarked.jpg"
	pickedPhoto   = "/shoot/picked.jpg"
	pairRAW       = "/shoot/pair.raw"
	pairJPEG      = "/shoot/pair.jpg"
)

var directLimits = suggest.Limits{PerRun: 100, PerDay: 1000}

func marksOf(t *testing.T, s *SQLiteStore, path string) (Flag, int) {
	t.Helper()
	var flag Flag
	var stars int
	require.NoError(t, s.inTransaction(func(tx *sql.Tx) (err error) {
		if flag, _, err = currentFlag(tx, path); err != nil {
			return err
		}
		stars, _, err = currentRating(tx, path)
		return err
	}))
	return flag, stars
}

func TestOnlyAPhotoWithoutAMarkIsMarkedAtOnce(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	require.NoError(t, s.SaveRatings(actor(s), []string{pairRAW}, 3))
	require.NoError(t, s.SaveRatings(actor(s), []string{pickedPhoto}, 1))

	stored, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{
		suggestion(unmarkedPhoto, FlagPick, 4, 1),
		suggestion(pickedPhoto, FlagReject, -1, 2),
		// One file of the pair has stars, so neither is marked.
		suggestion(pairRAW, FlagPick, -1, 3), suggestion(pairJPEG, FlagPick, -1, 3),
	}, directLimits)
	require.NoError(t, err)
	assert.Equal(t, [3]int{1, 2, 0}, [3]int{stored.Marked, stored.Waiting, stored.Unchanged})
	require.Len(t, stored.Changes, 1)

	flag, stars := marksOf(t, s, unmarkedPhoto)
	assert.Equal(t, FlagPick, flag)
	assert.Equal(t, 4, stars)
	flag, stars = marksOf(t, s, pickedPhoto)
	assert.Equal(t, FlagNone, flag)
	assert.Equal(t, 1, stars)
	flag, _ = marksOf(t, s, pairJPEG)
	assert.Equal(t, FlagNone, flag)
}

func TestSettingItAgainDoesNotChangeADirectMark(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	_, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{suggestion(unmarkedPhoto, FlagPick, -1, 1)}, directLimits)
	require.NoError(t, err)
	stored, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{suggestion(unmarkedPhoto, FlagReject, -1, 1)}, directLimits)
	require.NoError(t, err)
	assert.Equal(t, 0, stored.Marked)
	flag, _ := marksOf(t, s, unmarkedPhoto)
	assert.Equal(t, FlagPick, flag)
}

func TestTakingBackLeavesWhatThePersonTouched(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	_, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{
		suggestion(unmarkedPhoto, FlagPick, 4, 1), suggestion(pickedPhoto, FlagPick, -1, 2),
	}, directLimits)
	require.NoError(t, err)
	// The person rates one and picks the other anew.
	require.NoError(t, s.SaveRatings(actor(s), []string{unmarkedPhoto}, 2))
	require.NoError(t, s.SaveSelection(actor(s), pickedPhoto, "/shoot", false))
	require.NoError(t, s.SaveSelection(actor(s), pickedPhoto, "/shoot", true))

	changes, err := s.TakeBackMarks(actor(s), []int64{claude.Run()}, nil)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, unmarkedPhoto, changes[0].Path)
	assert.True(t, changes[0].SetFlag)
	assert.False(t, changes[0].SetStars)

	flag, stars := marksOf(t, s, unmarkedPhoto)
	assert.Equal(t, FlagNone, flag)
	assert.Equal(t, 2, stars)
	flag, _ = marksOf(t, s, pickedPhoto)
	assert.Equal(t, FlagPick, flag)

	again, err := s.TakeBackMarks(actor(s), []int64{claude.Run()}, nil)
	require.NoError(t, err)
	assert.Empty(t, again)
}

func TestAMarkThatWasTakenAwayIsOnlySuggestedAfter(t *testing.T) {
	for name, away := range map[string]func(*SQLiteStore, trace.By) error{
		"cleared by the person": func(s *SQLiteStore, _ trace.By) error {
			return s.SaveSelection(actor(s), unmarkedPhoto, "/shoot", false)
		},
		"taken back": func(s *SQLiteStore, by trace.By) error {
			_, err := s.TakeBackMarks(actor(s), []int64{by.Run()}, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestStore(t)
			first := turn(t, s, "claude")
			pick := []suggest.Mark{suggestion(unmarkedPhoto, FlagPick, -1, 1)}
			_, err := s.SuggestAndMark(first, "/shoot", pick, directLimits)
			require.NoError(t, err)
			require.NoError(t, away(s, first))

			// Twice in the same turn, so that the first answer cannot clear the way.
			for _, by := range []trace.By{first, first, turn(t, s, "claude")} {
				stored, err := s.SuggestAndMark(by, "/shoot", pick, directLimits)
				require.NoError(t, err)
				assert.Equal(t, 0, stored.Marked)
				flag, _ := marksOf(t, s, unmarkedPhoto)
				assert.Equal(t, FlagNone, flag)
			}
		})
	}
}

func TestNamingAMarkedPhotoAgainKeepsItsUndo(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	marks := []suggest.Mark{suggestion(unmarkedPhoto, FlagPick, 4, 1)}
	_, err := s.SuggestAndMark(claude, "/shoot", marks, directLimits)
	require.NoError(t, err)
	require.NoError(t, s.SaveRatings(actor(s), []string{unmarkedPhoto}, 2))

	stored, err := s.SuggestAndMark(claude, "/shoot", marks, directLimits)
	require.NoError(t, err)
	assert.Equal(t, [3]int{0, 0, 1}, [3]int{stored.Marked, stored.Waiting, stored.Unchanged})
	changes, err := s.TakeBackMarks(actor(s), []int64{claude.Run()}, nil)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.True(t, changes[0].SetFlag, "the pick can still be taken back")
}

func TestStarsAnotherSetToTheSameNumberStay(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	_, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{suggestion(unmarkedPhoto, "", 4, 1)}, directLimits)
	require.NoError(t, err)
	// The person takes the stars off and gives the same number again.
	require.NoError(t, s.SaveRatings(actor(s), []string{unmarkedPhoto}, 0))
	require.NoError(t, s.SaveRatings(actor(s), []string{unmarkedPhoto}, 4))

	changes, err := s.TakeBackMarks(actor(s), []int64{claude.Run()}, nil)
	require.NoError(t, err)
	assert.Empty(t, changes)
	_, stars := marksOf(t, s, unmarkedPhoto)
	assert.Equal(t, 4, stars)
}

func TestTheRecordSaysWhoseMarkWasTakenBack(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	_, err := s.SuggestAndMark(claude, "/shoot", []suggest.Mark{suggestion(unmarkedPhoto, FlagPick, 4, 1)}, directLimits)
	require.NoError(t, err)
	_, err = s.TakeBackMarks(actor(s), []int64{claude.Run()}, nil)
	require.NoError(t, err)

	lines, err := s.RecordRows(0, 100)
	require.NoError(t, err)
	var taken int
	for i := range lines {
		if lines[i].Was == string(FlagPick) || lines[i].Was == "4" {
			assert.Equal(t, trace.KindAssistant, lines[i].WasBy.Kind, lines[i].Action)
			assert.Equal(t, "claude", lines[i].WasBy.Name, lines[i].Action)
			taken++
		}
	}
	assert.Equal(t, 2, taken)
}

func TestMarksSetAtOnceCountForTheDay(t *testing.T) {
	s := newTestStore(t)
	marks := []suggest.Mark{suggestion(unmarkedPhoto, FlagPick, -1, 1)}
	limits := suggest.Limits{PerRun: 10, PerDay: 1}
	_, err := s.SuggestAndMark(turn(t, s, "claude"), "/shoot", marks, limits)
	require.NoError(t, err)
	_, err = s.SuggestAndMark(turn(t, s, "claude"), "/shoot",
		[]suggest.Mark{suggestion(pickedPhoto, FlagPick, -1, 1)}, limits)
	require.ErrorIs(t, err, suggest.ErrTooMany)
	flag, _ := marksOf(t, s, pickedPhoto)
	assert.Equal(t, FlagNone, flag, "and nothing of the call is kept")
}
