package moves

import (
	"context"
	"cullsnap/internal/ratings"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRatings stands for the rating files, to see what a move asks of them.
type fakeRatings struct {
	stalled bool
	write   func()
}

func (f *fakeRatings) WriteWaiting(context.Context) { f.write() }

func (f *fakeRatings) DriveStalled(string) bool { return f.stalled }

// Every operation that moves files writes the waiting stars first, with the files
// locked, and moves nothing on a drive that does not answer.
func TestEveryMoveGuardsTheRatingFiles(t *testing.T) {
	// Each case gets a folder ready and returns the operation that moves in it.
	tests := map[string]func(t *testing.T, a *App, dir string) func() error{
		"move duplicates": func(t *testing.T, a *App, dir string) func() error {
			res, err := a.FindDuplicates(dir, 8)
			require.NoError(t, err)
			return func() error { _, err := a.MoveDuplicates(dir, proposedPaths(res)); return err }
		},
		"undo duplicates": func(t *testing.T, a *App, dir string) func() error {
			res, err := a.FindDuplicates(dir, 8)
			require.NoError(t, err)
			_, err = a.MoveDuplicates(dir, proposedPaths(res))
			require.NoError(t, err)
			return func() error { _, err := a.UndoDuplicateMove(dir); return err }
		},
		"move rejects": func(t *testing.T, a *App, dir string) func() error {
			require.NoError(t, a.SetPhotoFlags([]string{filepath.Join(dir, "a.jpg")}, dir, "reject"))
			plan, err := a.PlanRejects(dir, false, nil)
			require.NoError(t, err)
			return func() error { _, err := a.MoveRejects(dir, plan.ID); return err }
		},
		"undo rejects": func(t *testing.T, a *App, dir string) func() error {
			require.NoError(t, a.SetPhotoFlags([]string{filepath.Join(dir, "a.jpg")}, dir, "reject"))
			plan, err := a.PlanRejects(dir, false, nil)
			require.NoError(t, err)
			_, err = a.MoveRejects(dir, plan.ID)
			require.NoError(t, err)
			return func() error { _, err := a.UndoRejectMove(dir); return err }
		},
	}
	for name, ready := range tests {
		for _, stalled := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", drive not answering"}[stalled], func(t *testing.T) {
				a, _ := newDuplicatesApp(t)
				dir := newDuplicatesFolder(t)
				operation := ready(t, a, dir)
				before := snapshot(t, dir)
				written := 0
				a.Service.ratings = &fakeRatings{stalled: stalled, write: func() {
					written++
					if a.locks.Files.TryLock() {
						a.locks.Files.Unlock()
						t.Error("the stars are written without the lock on the files")
					}
					assert.Equal(t, before, snapshot(t, dir), "the stars are written before a file moves")
				}}

				err := operation()

				assert.Equal(t, 1, written)
				if stalled {
					require.ErrorIs(t, err, ratings.ErrDriveNotAnswering)
					assert.Equal(t, before, snapshot(t, dir))
					return
				}
				require.NoError(t, err)
				assert.NotEqual(t, before, snapshot(t, dir))
			})
		}
	}
}
