package moves

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/jobs"
	"cullsnap/internal/model"
	"cullsnap/internal/shots/shotstest"
	"cullsnap/internal/storage"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rejectsFolder is a folder of photos with an app to move its rejects.
type rejectsFolder struct {
	t   *testing.T
	a   *App
	dir string
}

func newRejectsFolder(t *testing.T, files map[string][]byte) *rejectsFolder {
	t.Helper()
	store, err := newTestStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	f := &rejectsFolder{t: t, a: NewApp(store), dir: t.TempDir()}
	for name, content := range files {
		if content == nil {
			content = []byte("content of " + name)
		}
		f.write(name, content)
	}
	return f
}

func (f *rejectsFolder) path(name string) string {
	return filepath.Join(f.dir, filepath.FromSlash(name))
}

func (f *rejectsFolder) paths(names ...string) []string {
	paths := make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, f.path(name))
	}
	return paths
}

func (f *rejectsFolder) write(name string, content []byte) {
	f.t.Helper()
	require.NoError(f.t, os.MkdirAll(filepath.Dir(f.path(name)), 0o755))
	require.NoError(f.t, os.WriteFile(f.path(name), content, 0o644))
}

func (f *rejectsFolder) flag(flag string, names ...string) {
	f.t.Helper()
	require.NoError(f.t, f.a.SetPhotoFlags(f.paths(names...), f.dir, flag))
}

// snapshot returns every file below the folder with its content.
func (f *rejectsFolder) snapshot() map[string]string {
	f.t.Helper()
	files := make(map[string]string)
	require.NoError(f.t, filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		require.NoError(f.t, err)
		name, err := filepath.Rel(f.dir, path)
		require.NoError(f.t, err)
		files[filepath.ToSlash(name)] = string(content)
		return nil
	}))
	return files
}

func (f *rejectsFolder) plan(withPartners bool) *RejectPlan {
	f.t.Helper()
	plan, err := f.a.PlanRejects(f.dir, withPartners, nil)
	require.NoError(f.t, err)
	return plan
}

func (f *rejectsFolder) move(plan *RejectPlan) *MoveRejectsResult {
	f.t.Helper()
	res, err := f.a.MoveRejects(f.dir, plan.ID)
	require.NoError(f.t, err)
	return res
}

func (f *rejectsFolder) undo() *UndoDuplicatesResult {
	f.t.Helper()
	res, err := f.a.UndoRejectMove(f.dir)
	require.NoError(f.t, err)
	require.Empty(f.t, res.Errors)
	return res
}

// movedNames returns the files of a snapshot that are in a rejects folder, by the
// name they had before.
func movedNames(before, after map[string]string) []string {
	var moved []string
	for name := range before {
		if _, ok := after[name]; !ok {
			moved = append(moved, name)
		}
	}
	return moved
}

// Every row of the table of the design: what moves, and that an undo brings back
// every byte.
func TestMoveRejects(t *testing.T) {
	still := shotstest.LiveJPEG(t, shotstest.LiveID)
	video := shotstest.LiveMOV(shotstest.LiveID, nil)
	pair := map[string][]byte{"IMG_1.JPG": nil, "IMG_1.CR3": nil, "IMG_1.xmp": nil, "IMG_1.CR3.xmp": nil, "IMG_1.JPG.xmp": nil, "IMG_2.JPG": nil}
	live := map[string][]byte{"IMG_1.JPG": still, "IMG_1.MOV": video, "IMG_1.MOV.xmp": nil, "IMG_1.xmp": nil}
	tests := []struct {
		name         string
		files        map[string][]byte
		picked       []string
		rejected     []string
		withPartners bool
		moves        []string
		partnersStay int
	}{
		{
			name: "a photo with its edits", files: map[string][]byte{"a.jpg": nil, "a.xmp": nil, "b.jpg": nil, "b.xmp": nil},
			rejected: []string{"a.jpg"}, moves: []string{"a.jpg", "a.xmp"},
		},
		{
			name: "RAW and JPEG, both rejected", files: pair, rejected: []string{"IMG_1.JPG", "IMG_1.CR3"},
			moves: []string{"IMG_1.JPG", "IMG_1.CR3", "IMG_1.xmp", "IMG_1.CR3.xmp", "IMG_1.JPG.xmp"},
		},
		{
			name: "only the RAW", files: pair, rejected: []string{"IMG_1.CR3"},
			moves: []string{"IMG_1.CR3", "IMG_1.xmp", "IMG_1.CR3.xmp"}, partnersStay: 1,
		},
		{
			name: "only the JPEG", files: pair, rejected: []string{"IMG_1.JPG"},
			moves: []string{"IMG_1.JPG", "IMG_1.JPG.xmp"}, partnersStay: 1,
		},
		{
			name: "with partners", files: pair, rejected: []string{"IMG_1.JPG"}, withPartners: true,
			moves: []string{"IMG_1.JPG", "IMG_1.CR3", "IMG_1.xmp", "IMG_1.CR3.xmp", "IMG_1.JPG.xmp"},
		},
		{
			name: "a picked partner never moves", files: pair, picked: []string{"IMG_1.CR3"},
			rejected: []string{"IMG_1.JPG"}, withPartners: true,
			moves: []string{"IMG_1.JPG", "IMG_1.JPG.xmp"}, partnersStay: 1,
		},
		{
			name: "a Live Photo", files: live, rejected: []string{"IMG_1.JPG"},
			moves: []string{"IMG_1.JPG", "IMG_1.MOV", "IMG_1.MOV.xmp", "IMG_1.xmp"},
		},
		{
			name: "a Live Photo with a picked video", files: live, picked: []string{"IMG_1.MOV"},
			rejected: []string{"IMG_1.JPG"}, moves: []string{"IMG_1.JPG", "IMG_1.xmp"},
		},
		{
			name: "only the video of a Live Photo", files: live, rejected: []string{"IMG_1.MOV"},
			moves: []string{"IMG_1.MOV", "IMG_1.MOV.xmp"},
		},
		{
			name: "a video", files: map[string][]byte{"clip.mp4": nil, "clip.mp4.xmp": nil, "clip.xmp": nil, "clip.jpg": nil},
			rejected: []string{"clip.mp4"}, moves: []string{"clip.mp4", "clip.mp4.xmp"},
		},
		{
			name: "a video takes the edits named after its name alone", files: map[string][]byte{"clip.mp4": nil, "clip.xmp": nil},
			rejected: []string{"clip.mp4"}, moves: []string{"clip.mp4", "clip.xmp"},
		},
		{
			name: "a subfolder", files: map[string][]byte{"day2/a.jpg": nil, "a.jpg": nil},
			rejected: []string{"day2/a.jpg"}, moves: []string{"day2/a.jpg"},
		},
		{
			name: "a folder of the user called rejected", files: map[string][]byte{"rejected/a.jpg": nil},
			rejected: []string{"rejected/a.jpg"}, moves: []string{"rejected/a.jpg"},
		},
		{
			name:     "hidden files and folders CullSnap moved photos into stay",
			files:    map[string][]byte{"duplicates/a.jpg": nil, "CullSnap Rejects/b.jpg": nil, ".hidden/c.jpg": nil, "._d.jpg": nil},
			rejected: []string{"duplicates/a.jpg", "CullSnap Rejects/b.jpg", ".hidden/c.jpg", "._d.jpg"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRejectsFolder(t, tt.files)
			f.flag("pick", tt.picked...)
			f.flag("reject", tt.rejected...)
			before := f.snapshot()

			plan := f.plan(tt.withPartners)
			assert.Equal(t, tt.partnersStay, plan.PartnersStay)
			assert.Equal(t, len(tt.moves), plan.Files)
			assert.Empty(t, plan.NotFound)
			res := f.move(plan)
			assert.Empty(t, res.Errors)
			assert.Empty(t, res.Skipped)
			after := f.snapshot()
			assert.ElementsMatch(t, tt.moves, movedNames(before, after))
			assert.Len(t, after, len(before), "nothing is lost or added")
			for _, m := range res.Moved {
				assert.Equal(t, filepath.Join(filepath.Dir(m.OriginalPath), "CullSnap Rejects", filepath.Base(m.OriginalPath)), m.MovedPath)
			}

			again := f.plan(tt.withPartners)
			assert.Empty(t, again.Shots, "moved photos are not planned again")
			assert.Empty(t, again.NotFound, "moved photos are not missing")
			assert.Equal(t, len(tt.moves), again.UndoCount)

			assert.Equal(t, len(tt.moves), f.undo().Restored)
			assert.Equal(t, before, f.snapshot())
			rejected, err := f.a.GetRejected(f.dir)
			require.NoError(t, err)
			assert.ElementsMatch(t, f.paths(tt.rejected...), rejected, "an undo brings the flags back")
		})
	}
}

func TestMoveRejectsSkipsWhatChanged(t *testing.T) {
	changes := map[string]func(f *rejectsFolder){
		"picked":                   func(f *rejectsFolder) { f.flag("pick", "a.jpg") },
		"no longer rejected":       func(f *rejectsFolder) { f.flag("none", "a.jpg") },
		"one of a pair unrejected": func(f *rejectsFolder) { f.flag("none", "a.cr3") },
		"one of a pair picked":     func(f *rejectsFolder) { f.flag("pick", "a.cr3") },
		"the partner is gone":      func(f *rejectsFolder) { require.NoError(t, os.Remove(f.path("a.cr3"))) },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "a.cr3": nil})
			f.flag("reject", "a.jpg", "a.cr3")
			plan := f.plan(false)
			change(f)
			before := f.snapshot()

			res := f.move(plan)
			assert.Equal(t, f.paths("a.jpg"), res.Skipped)
			assert.Empty(t, res.Moved)
			assert.Equal(t, before, f.snapshot())
		})
	}
}

// A key can be pressed while a long move runs.
func TestMoveRejectsChecksFlagsRightBeforeEachShot(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "b.jpg": nil, "c.jpg": nil})
	f.flag("reject", "a.jpg", "b.jpg", "c.jpg")
	plan := f.plan(false)

	res, err := f.a.moveRejects(context.Background(), f.dir, plan.ID, func(current, _ int, _ string) {
		if current == 1 {
			f.flag("pick", "b.jpg")
		}
	})
	require.NoError(t, err)
	assert.Equal(t, f.paths("b.jpg"), res.Skipped)
	assert.Len(t, res.Moved, 2)
	assert.FileExists(t, f.path("b.jpg"))
}

func TestMoveRejectsAcceptsOnlyItsPlanOnce(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil})
	f.flag("reject", "a.jpg")
	_, err := f.a.MoveRejects(f.dir, "")
	require.Error(t, err, "no plan yet")
	plan := f.plan(false)

	_, err = f.a.MoveRejects(f.dir, plan.ID+"x")
	require.Error(t, err)
	_, err = f.a.MoveRejects(t.TempDir(), plan.ID)
	require.Error(t, err, "another folder")
	assert.FileExists(t, f.path("a.jpg"))

	f.move(plan)
	f.undo()
	_, err = f.a.MoveRejects(f.dir, plan.ID)
	require.Error(t, err, "used already")
}

// An edit file that appears after the plan was shown belongs to its photo.
func TestMoveRejectsTakesNewEditFiles(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil})
	f.flag("reject", "a.jpg")
	plan := f.plan(false)
	f.write("a.xmp", []byte("five stars"))

	res := f.move(plan)
	assert.Len(t, res.Moved, 2)
	assert.FileExists(t, f.path("CullSnap Rejects/a.xmp"))
}

func TestPlanRejectsListsWhatIsGone(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "card/b.jpg": nil})
	f.flag("reject", "a.jpg", "card/b.jpg")
	require.NoError(t, os.Remove(f.path("a.jpg")))
	require.NoError(t, os.RemoveAll(f.path("card")))

	plan := f.plan(false)
	assert.Empty(t, plan.Shots)
	assert.ElementsMatch(t, f.paths("a.jpg", "card/b.jpg"), plan.NotFound)
}

func TestMoveRejectsCancel(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "b.jpg": nil})
	f.flag("reject", "a.jpg", "b.jpg")
	plan := f.plan(false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	res, err := f.a.moveRejects(ctx, f.dir, plan.ID, func(int, int, string) { cancel() })
	require.NoError(t, err)
	assert.True(t, res.Cancelled)
	assert.Len(t, res.Moved, 1)
	assert.FileExists(t, f.path("b.jpg"))
}

// A name can be taken in the rejects folder, and again on the way back. Then the
// photo keeps its flag and stars under its new name.
func TestMoveRejectsNeverReplacesAFile(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine"), "CullSnap Rejects/a.jpg": []byte("older")})
	f.flag("reject", "a.jpg")
	require.NoError(t, f.a.SetPhotoRating(f.path("a.jpg"), 4))

	f.move(f.plan(false))
	assert.Equal(t, map[string]string{"CullSnap Rejects/a.jpg": "older", "CullSnap Rejects/a_1.jpg": "mine"}, f.snapshot())

	f.write("a.jpg", []byte("newcomer"))
	res := f.undo()
	assert.Equal(t, f.paths("a_1.jpg"), res.Renamed)
	assert.Equal(t, map[string]string{"CullSnap Rejects/a.jpg": "older", "a.jpg": "newcomer", "a_1.jpg": "mine"}, f.snapshot())
	rejected, err := f.a.GetRejected(f.dir)
	require.NoError(t, err)
	assert.Equal(t, f.paths("a_1.jpg"), rejected)
	ratings, err := f.a.GetRatingsForDirectory(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{f.path("a_1.jpg"): 4}, ratings)
}

// Undoing duplicates must never bring rejects back, and the other way round.
func TestUndoKeepsDuplicatesAndRejectsApart(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "b.jpg": nil, "c.jpg": nil})
	f.flag("reject", "a.jpg")
	f.move(f.plan(false))
	require.NoError(t, f.a.saveSimilarGroups(f.dir, []DuplicateGroup{{
		Keep:       DuplicateShot{Files: []model.Photo{{Path: f.path("c.jpg")}}},
		Duplicates: []DuplicateShot{{Files: []model.Photo{{Path: f.path("b.jpg")}}}},
	}}))
	_, err := f.a.MoveDuplicates(f.dir, f.paths("b.jpg"))
	require.NoError(t, err)

	// The reject was moved first, but its undo is still offered.
	f.undo()
	assert.FileExists(t, f.path("a.jpg"))
	assert.FileExists(t, f.path("duplicates/b.jpg"))

	f.move(f.plan(false))
	_, err = f.a.UndoDuplicateMove(f.dir)
	require.NoError(t, err)
	assert.FileExists(t, f.path("b.jpg"))
	assert.FileExists(t, f.path("CullSnap Rejects/a.jpg"))
}

// The database learns of each move before the file moves, so a new app can finish
// the undo of a move that a crash interrupted after any step.
func TestUndoRejectMoveAfterRestart(t *testing.T) {
	files := []string{"a.jpg", "a.cr3"}
	for moved := range len(files) + 1 {
		t.Run(fmt.Sprintf("%d files moved", moved), func(t *testing.T) {
			f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "a.cr3": nil})
			f.flag("reject", files...)
			before := f.snapshot()
			require.NoError(t, os.MkdirAll(f.path("CullSnap Rejects"), 0o755))
			// Both are recorded before the first one moves.
			for _, name := range files {
				_, err := f.a.store.RecordMove(actor(f.a.store), storage.MoveReject, 1, f.dir, f.path(name), f.path("CullSnap Rejects/"+name), int64(len(before[name])))
				require.NoError(t, err)
			}
			for _, name := range files[:moved] {
				require.NoError(t, os.Rename(f.path(name), f.path("CullSnap Rejects/"+name)))
			}

			res, err := NewApp(f.a.store).UndoRejectMove(f.dir)
			require.NoError(t, err)
			assert.Empty(t, res.Errors)
			assert.Equal(t, before, f.snapshot())
		})
	}
}

// The window lists the move and its undo with the other background work.
func TestMoveRejectsIsListedAsAJob(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil})
	f.flag("reject", "a.jpg")
	last := func() jobs.Job {
		list := f.a.GetJobs()
		require.NotEmpty(t, list)
		return list[len(list)-1]
	}

	f.move(f.plan(false))
	assert.Equal(t, jobRejects, last().Kind)
	assert.Equal(t, int64(1), last().Done)
	f.undo()
	assert.Equal(t, jobRejectsUndo, last().Kind)
}

// A file that later gets the old name of a moved reject was not rejected.
func TestPlanRejectsLeavesNewcomerAlone(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
	f.flag("reject", "a.jpg")
	f.move(f.plan(false))
	f.write("a.jpg", []byte("newcomer"))

	plan := f.plan(false)
	assert.Empty(t, plan.Shots)
	assert.Empty(t, plan.NotFound)

	// Unless the person rejects it too. The clock of Windows is coarse.
	time.Sleep(20 * time.Millisecond)
	f.flag("reject", "a.jpg")
	assert.Len(t, f.plan(false).Shots, 1)
}

// Put back by hand, or never moved: it is the rejected photo itself.
func TestPlanRejectsListsPhotoThatIsBack(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil})
	f.flag("reject", "a.jpg")
	f.move(f.plan(false))
	require.NoError(t, os.Rename(f.path("CullSnap Rejects/a.jpg"), f.path("a.jpg")))

	assert.Len(t, f.plan(false).Shots, 1)
}

// What the person marked after the move is about the file that has the name now.
func TestUndoLeavesTheNewcomerItsMarks(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine"), "b.jpg": []byte("mine too")})
	f.flag("reject", "a.jpg", "b.jpg")
	require.NoError(t, f.a.SetPhotoRatings(f.paths("a.jpg", "b.jpg"), 2))
	f.move(f.plan(false))

	f.write("a.jpg", []byte("newcomer"))
	f.write("b.jpg", []byte("unmarked newcomer"))
	time.Sleep(20 * time.Millisecond)
	f.flag("pick", "a.jpg")
	require.NoError(t, f.a.SetPhotoRating(f.path("a.jpg"), 5))
	f.undo()

	ratings, err := f.a.GetRatingsForDirectory(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{f.path("a.jpg"): 5, f.path("b_1.jpg"): 2}, ratings)
	picked, err := f.a.GetSelections(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{f.path("a.jpg"): true}, picked)
	rejected, err := f.a.GetRejected(f.dir)
	require.NoError(t, err)
	assert.Equal(t, f.paths("b_1.jpg"), rejected)
}

// A video keeps its edits when a name is taken, on the way there and back.
func TestMoveRejectsNumbersVideoWithItsEdits(t *testing.T) {
	for _, ext := range []string{".mp4", ".mov", ".webm", ".mkv", ".avi"} {
		t.Run(ext, func(t *testing.T) {
			clip, edits := "clip"+ext, "clip"+ext+".xmp"
			f := newRejectsFolder(t, map[string][]byte{
				clip: []byte("video"), edits: []byte("edits"), "CullSnap Rejects/" + clip: []byte("older"),
			})
			f.flag("reject", clip)
			f.move(f.plan(false))
			assert.Equal(t, map[string]string{
				"CullSnap Rejects/" + clip:               "older",
				"CullSnap Rejects/clip_1" + ext:          "video",
				"CullSnap Rejects/clip_1" + ext + ".xmp": "edits",
			}, f.snapshot())

			f.write(clip, []byte("newcomer"))
			f.undo()
			assert.Equal(t, map[string]string{
				"CullSnap Rejects/" + clip: "older",
				clip:                       "newcomer",
				"clip_1" + ext:             "video",
				"clip_1" + ext + ".xmp":    "edits",
			}, f.snapshot())
		})
	}
}

// The flag of a moved photo is not that of a later file under its name, also after
// the folder was emptied, or when Find Duplicates did the move.
func TestPlanRejectsLeavesLaterFileAlone(t *testing.T) {
	t.Run("the folder was emptied", func(t *testing.T) {
		f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
		f.flag("reject", "a.jpg")
		f.move(f.plan(false))
		require.NoError(t, os.RemoveAll(f.path("CullSnap Rejects")))
		f.write("a.jpg", []byte("another photo"))

		assert.Empty(t, f.plan(false).Shots)
	})
	t.Run("moved as a duplicate", func(t *testing.T) {
		f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
		f.flag("reject", "a.jpg")
		time.Sleep(20 * time.Millisecond)
		moves, err := filemove.Together([]string{f.path("a.jpg")}, filemove.DuplicatesFolder,
			&moveJournal{store: f.a.store, kind: storage.MoveDuplicate, batchID: time.Now().UnixNano(), dir: f.dir})
		require.NoError(t, err)
		require.Len(t, moves, 1)
		f.write("a.jpg", []byte("newcomer"))

		assert.Empty(t, f.plan(false).Shots)
	})
}

// Marks made on a photo while it was in the folder come back with it.
func TestUndoKeepsPickMadeInRejectsFolder(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
	f.flag("reject", "a.jpg")
	f.move(f.plan(false))
	time.Sleep(20 * time.Millisecond)
	// As the window does with the folder of rejects open.
	require.NoError(t, f.a.SetPhotoFlags(f.paths("CullSnap Rejects/a.jpg"), f.path("CullSnap Rejects"), "pick"))
	require.NoError(t, f.a.SetPhotoRating(f.path("CullSnap Rejects/a.jpg"), 4))
	f.undo()

	picked, err := f.a.GetSelections(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{f.path("a.jpg"): true}, picked)
	ratings, err := f.a.GetRatingsForDirectory(f.dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{f.path("a.jpg"): 4}, ratings)
	rejected, err := f.a.GetRejected(f.dir)
	require.NoError(t, err)
	assert.Empty(t, rejected)
}

// A numbered name under which another photo's marks are stored is not free.
func TestUndoLeavesMarksUnderNumberedName(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine"), "a_1.jpg": []byte("other")})
	f.flag("reject", "a.jpg")
	require.NoError(t, f.a.SetPhotoRating(f.path("a_1.jpg"), 5))
	f.move(f.plan(false))
	require.NoError(t, os.Remove(f.path("a_1.jpg")))
	f.write("a.jpg", []byte("newcomer"))
	f.undo()

	assert.FileExists(t, f.path("a_2.jpg"))
	ratings, err := f.a.GetRatingsForDirectory(f.dir)
	require.NoError(t, err)
	assert.Equal(t, 5, ratings[f.path("a_1.jpg")])
}

// An export reads the files of a shot while it holds the files.
func TestRejectMoveAndUndoWaitForOtherWorkOnShots(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil})
	f.flag("reject", "a.jpg")
	plan := f.plan(false)

	waits := func(run func() error, unchanged string) {
		t.Helper()
		f.a.locks.Files.Lock()
		done := make(chan error, 1)
		go func() { done <- run() }()
		select {
		case <-done:
			t.Error("did not wait")
		case <-time.After(200 * time.Millisecond):
		}
		assert.FileExists(t, f.path(unchanged))
		f.a.locks.Files.Unlock()
		require.NoError(t, <-done)
	}
	waits(func() error { _, err := f.a.MoveRejects(f.dir, plan.ID); return err }, "a.jpg")
	waits(func() error { _, err := f.a.UndoRejectMove(f.dir); return err }, "CullSnap Rejects/a.jpg")
	assert.FileExists(t, f.path("a.jpg"))
}

// A moved reject that is gone leaves no flag for a later file of its name.
func TestUndoForgetsMarksOfMissingPhoto(t *testing.T) {
	for _, newcomerFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("newcomer before the undo: %t", newcomerFirst), func(t *testing.T) {
			f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
			f.flag("reject", "a.jpg")
			require.NoError(t, f.a.SetPhotoRating(f.path("a.jpg"), 3))
			f.move(f.plan(false))
			require.NoError(t, os.RemoveAll(f.path("CullSnap Rejects")))

			if newcomerFirst {
				f.write("a.jpg", []byte("another photo"))
			}
			assert.Len(t, f.undo().Missing, 1)
			if !newcomerFirst {
				f.write("a.jpg", []byte("another photo"))
			}

			assert.Empty(t, f.plan(false).Shots)
			ratings, err := f.a.GetRatingsForDirectory(f.dir)
			require.NoError(t, err)
			assert.Empty(t, ratings)
		})
	}
}

// The marks of a photo that is still moved away survive when a later photo of its
// name goes missing.
func TestUndoKeepsMarksOfAnEarlierMove(t *testing.T) {
	later := map[string]func(f *rejectsFolder){
		"moved as a duplicate": func(f *rejectsFolder) {
			moves, err := filemove.Together([]string{f.path("a.jpg")}, filemove.DuplicatesFolder,
				&moveJournal{store: f.a.store, kind: storage.MoveDuplicate, batchID: time.Now().UnixNano(), dir: f.dir})
			require.NoError(t, err)
			require.Len(t, moves, 1)
			require.NoError(t, os.RemoveAll(f.path("duplicates")))
			res, err := f.a.UndoDuplicateMove(f.dir)
			require.NoError(t, err)
			assert.Len(t, res.Missing, 1)
		},
		"moved as a reject": func(f *rejectsFolder) {
			f.flag("reject", "a.jpg")
			res := f.move(f.plan(false))
			require.Len(t, res.Moved, 1)
			require.NoError(t, os.Remove(res.Moved[0].MovedPath))
			assert.Len(t, f.undo().Missing, 1)
		},
	}
	for name, loseLaterPhoto := range later {
		t.Run(name, func(t *testing.T) {
			f := newRejectsFolder(t, map[string][]byte{"a.jpg": []byte("mine")})
			f.flag("reject", "a.jpg")
			require.NoError(t, f.a.SetPhotoRating(f.path("a.jpg"), 3))
			f.move(f.plan(false))
			// The clock of Windows is coarse.
			time.Sleep(20 * time.Millisecond)
			f.write("a.jpg", []byte("a later photo"))
			loseLaterPhoto(f)

			assert.Equal(t, 1, f.undo().Restored)
			ratings, err := f.a.GetRatingsForDirectory(f.dir)
			require.NoError(t, err)
			assert.Equal(t, map[string]int{f.path("a.jpg"): 3}, ratings)
			rejected, err := f.a.GetRejected(f.dir)
			require.NoError(t, err)
			assert.Equal(t, f.paths("a.jpg"), rejected)
		})
	}
}

func TestPlanRejectsLeavesWhatTheWindowDoesNotShow(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"IMG_1.jpg": nil, "IMG_1.cr3": nil, "IMG_2.jpg": nil})
	f.flag(string(storage.FlagReject), "IMG_1.jpg", "IMG_2.jpg")

	plan, err := f.a.PlanRejects(f.dir, false, f.paths("IMG_1.jpg"))
	require.NoError(t, err)
	require.Len(t, plan.Shots, 1)
	require.Equal(t, f.path("IMG_2.jpg"), plan.Shots[0].Photo)
	require.Empty(t, plan.NotFound)
	res := f.move(plan)
	require.Len(t, res.Moved, 1)
	require.Empty(t, res.Skipped)

	count, err := f.a.GetRejectUndoCount(f.dir)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

// A drive that stopped answering leaves its plan running for good, so plans cannot
// wait for each other, and an earlier one can end after the one on screen.
func TestMoveRejectsAcceptsTheShownPlanWhenAnotherEndsLater(t *testing.T) {
	f := newRejectsFolder(t, map[string][]byte{"a.jpg": nil, "a.cr3": nil})
	f.flag("reject", "a.jpg")

	shown := f.plan(false)
	later := f.plan(true)
	require.NotEqual(t, shown.ID, later.ID)

	res := f.move(shown)
	require.Len(t, res.Moved, 1)
	assert.Equal(t, f.path("a.jpg"), res.Moved[0].OriginalPath)
}

func TestPlanRejectsKeepsAHalfRejectedPairBesideARejectedHEIC(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		leave string
		want  []string
	}{
		{"RAW and JPEG", []string{"a.cr3", "a.jpg", "a.heic"}, "a.jpg", []string{"a.heic"}},
		{"the RAW is rejected", []string{"a.cr3", "a.jpg", "a.heic"}, "a.cr3", []string{"a.heic"}},
		{"nothing is held", []string{"a.cr3", "a.jpg", "a.heic"}, "", []string{"a.cr3", "a.heic", "a.jpg"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := make(map[string][]byte, len(tt.files))
			for _, name := range tt.files {
				files[name] = nil
			}
			f := newRejectsFolder(t, files)
			f.flag("reject", "a.heic")
			var leave []string
			if tt.leave != "" {
				f.flag("reject", tt.leave)
				leave = f.paths(tt.leave)
			}

			plan, err := f.a.PlanRejects(f.dir, true, leave)

			require.NoError(t, err)
			require.Len(t, plan.Shots, 1)
			assert.ElementsMatch(t, f.paths(tt.want...), plan.Shots[0].Files)
		})
	}
}
