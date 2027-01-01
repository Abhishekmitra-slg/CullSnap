package moves

import (
	"cullsnap/internal/model"
	"cullsnap/internal/storage"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreferMarked(t *testing.T) {
	// The search would keep the first of three photos.
	tests := []struct {
		name    string
		chosen  []bool // the person's choice of what stays, if one was made
		flags   map[string]storage.Flag
		ratings map[string]int
		keep    []bool
		reasons []string
	}{
		{name: "no marks", keep: []bool{true, false, false}, reasons: []string{"Sharpest", "", ""}},
		{
			name: "stars come first", ratings: map[string]int{"b": 2},
			keep: []bool{false, true, false}, reasons: []string{"", "Your stars", ""},
		},
		{
			name: "a pick counts more than stars", flags: map[string]storage.Flag{"c": storage.FlagPick},
			ratings: map[string]int{"b": 5}, keep: []bool{false, true, true}, reasons: []string{"", "", "Your pick"},
		},
		{
			name: "among equals the search decides", ratings: map[string]int{"a": 3, "b": 3},
			keep: []bool{true, true, false}, reasons: []string{"Sharpest", "", ""},
		},
		{
			name: "a rejected photo counts for nothing", flags: map[string]storage.Flag{"b": storage.FlagReject},
			ratings: map[string]int{"b": 5}, keep: []bool{true, false, false}, reasons: []string{"Sharpest", "", ""},
		},
		{
			name: "a Live Photo's video can be the marked file", flags: map[string]storage.Flag{"c.mov": storage.FlagPick},
			keep: []bool{false, false, true}, reasons: []string{"", "", "Your pick"},
		},
		{
			name: "the person's choice stays", chosen: []bool{true, false, true}, ratings: map[string]int{"b": 1},
			keep: []bool{true, true, true}, reasons: []string{"", "Your stars", ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			group := SimilarGroup{chosen: tt.chosen != nil}
			for i, path := range []string{"a", "b", "c"} {
				shot := SimilarShot{Keep: i == 0, DuplicateShot: DuplicateShot{Files: []model.Photo{{Path: path}}, Sidecars: []string{path + ".mov"}}}
				if i == 0 {
					shot.Reason = "Sharpest"
				}
				if tt.chosen != nil {
					shot.Keep = tt.chosen[i]
				}
				group.Shots = append(group.Shots, shot)
			}

			preferMarked(&group, tt.flags, tt.ratings)

			for i, shot := range group.Shots {
				assert.Equal(t, tt.keep[i], shot.Keep, "keep of %d", i)
				assert.Equal(t, tt.reasons[i], shot.Reason, "reason of %d", i)
			}
		})
	}
}

func TestSimilarGroupsPutStarsFirst(t *testing.T) {
	a, store := newDuplicatesApp(t)
	dir := newPairFolder(t, "IMG_1", "IMG_2")
	res := searched(t, a, dir)
	kept := res.DuplicateGroups[0].Keep.Files[0].Path
	starred := res.DuplicateGroups[0].Duplicates[0].Files[0].Path
	require.NoError(t, store.SaveRating(actor(store), starred, 2))

	groups, err := a.GetSimilarGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	for _, shot := range groups[0].Shots {
		isStarred := shot.Files[0].Path == starred || shot.Files[1].Path == starred
		assert.Equal(t, isStarred, shot.Keep)
		assert.Equal(t, map[bool]string{true: reasonStars}[isStarred], shot.Reason)
	}
	require.NotEqual(t, kept, starred)
}
