package storage

import (
	"cullsnap/internal/suggest"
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
