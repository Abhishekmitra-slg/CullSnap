package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangeMarks(t *testing.T) {
	// Before each case: a is picked, b has 4 stars, c is picked with 3 stars.
	before := struct {
		flags map[string]Flag
		stars map[string]int
	}{
		map[string]Flag{"/s/a.jpg": FlagPick, "/s/b.jpg": FlagNone, "/s/c.jpg": FlagPick},
		map[string]int{"/s/b.jpg": 4, "/s/c.jpg": 3},
	}
	flag := func(path, from, to string) MarkChange {
		return MarkChange{Path: path, SetFlag: true, FlagFrom: from, FlagTo: to}
	}
	stars := func(path string, from, to int) MarkChange {
		return MarkChange{Path: path, SetStars: true, StarsFrom: from, StarsTo: to}
	}

	tests := []struct {
		name      string
		changes   []MarkChange
		wantLeft  []string
		wantErr   string
		wantFlags map[string]Flag
		wantStars map[string]int
	}{
		{
			name:      "a flag leaves the stars",
			changes:   []MarkChange{flag("/s/c.jpg", "pick", "reject")},
			wantFlags: map[string]Flag{"/s/a.jpg": FlagPick, "/s/b.jpg": FlagNone, "/s/c.jpg": FlagReject},
			wantStars: before.stars,
		},
		{
			name:      "stars leave the flag",
			changes:   []MarkChange{stars("/s/c.jpg", 3, 0)},
			wantFlags: before.flags,
			wantStars: map[string]int{"/s/b.jpg": 4},
		},
		{
			name: "both at once, each file its own values",
			changes: []MarkChange{
				{Path: "/s/a.jpg", SetFlag: true, FlagFrom: "pick", FlagTo: "none", SetStars: true, StarsTo: 2},
				stars("/s/b.jpg", 4, 5),
			},
			wantFlags: map[string]Flag{"/s/a.jpg": FlagNone, "/s/b.jpg": FlagNone, "/s/c.jpg": FlagPick},
			wantStars: map[string]int{"/s/a.jpg": 2, "/s/b.jpg": 5, "/s/c.jpg": 3},
		},
		{
			name: "a file that changed meanwhile is left out whole",
			changes: []MarkChange{
				flag("/s/a.jpg", "reject", "none"),
				{Path: "/s/c.jpg", SetFlag: true, FlagFrom: "pick", FlagTo: "none", SetStars: true, StarsFrom: 1},
				stars("/s/b.jpg", 4, 1),
			},
			wantLeft:  []string{"/s/a.jpg", "/s/c.jpg"},
			wantFlags: before.flags,
			wantStars: map[string]int{"/s/b.jpg": 1, "/s/c.jpg": 3},
		},
		{
			name:      "a bad flag changes nothing",
			changes:   []MarkChange{flag("/s/a.jpg", "pick", "none"), flag("/s/b.jpg", "none", "maybe")},
			wantErr:   "unknown flag",
			wantFlags: before.flags,
			wantStars: before.stars,
		},
		{
			name:      "bad stars change nothing",
			changes:   []MarkChange{flag("/s/a.jpg", "pick", "none"), stars("/s/b.jpg", 4, 6)},
			wantErr:   "between 0 and 5",
			wantFlags: before.flags,
			wantStars: before.stars,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			defer func() { require.NoError(t, store.Close()) }()
			require.NoError(t, store.SetFlags(actor(store), []string{"/s/a.jpg", "/s/c.jpg"}, "/s", FlagPick))
			require.NoError(t, store.SaveRatings(actor(store), []string{"/s/b.jpg"}, 4))
			require.NoError(t, store.SaveRatings(actor(store), []string{"/s/c.jpg"}, 3))

			left, err := store.ChangeMarks(actor(store), "/s", test.changes)

			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, test.wantLeft, left)
			flags, err := store.FlagsOf([]string{"/s/a.jpg", "/s/b.jpg", "/s/c.jpg"})
			require.NoError(t, err)
			assert.Equal(t, test.wantFlags, flags)
			ratings, err := store.GetRatingsInDirectory("/s")
			require.NoError(t, err)
			assert.Equal(t, test.wantStars, ratings)
		})
	}
}

func TestChangeMarksChangesNothingWhenAWriteFails(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()
	_, err = store.db.Exec(`CREATE TRIGGER fail_b BEFORE INSERT ON ratings WHEN NEW.path = '/s/b.jpg'
		BEGIN SELECT RAISE(ABORT, 'no room'); END`)
	require.NoError(t, err)

	_, err = store.ChangeMarks(actor(store), "/s", []MarkChange{
		{Path: "/s/a.jpg", SetStars: true, StarsTo: 1},
		{Path: "/s/b.jpg", SetStars: true, StarsTo: 2},
	})

	require.ErrorContains(t, err, "no room")
	ratings, err := store.GetRatingsInDirectory("/s")
	require.NoError(t, err)
	assert.Empty(t, ratings)
}
