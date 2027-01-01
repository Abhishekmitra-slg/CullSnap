package app

import (
	"context"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/filemove"
	"cullsnap/internal/imports"
	"cullsnap/internal/paths"
	"cullsnap/internal/ratings"
	"cullsnap/internal/storage"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMoveApp(t *testing.T) *App {
	t.Helper()
	a, _ := newImportsApp(t)
	return a
}

func writePhoto(t *testing.T, path, content string) {
	t.Helper()
	makeDir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// crashJournal stops the program inside Find Duplicates, when a name has been
// reserved and before the file moves. With record it first saves the move.
type crashJournal struct{ record func(original, moved string) }

func (j crashJournal) RecordMove(original, moved string, _ int64) (int64, error) {
	if j.record != nil {
		j.record(original, moved)
	}
	panic("crash")
}

func (crashJournal) ForgetMove(int64) error { return nil }

func TestStartupMovesEverythingSaved(t *testing.T) {
	a := newMoveApp(t)
	old := filepath.Join(a.config().CacheDir, "imports")
	source := filepath.Join(old, "phone")
	photo := filepath.Join(source, "a.jpg")
	writePhoto(t, photo, "photo a")

	store := a.store
	require.NoError(t, store.SaveSelection(actor(store), photo, source, true))
	require.NoError(t, store.AddRecent(source))
	require.NoError(t, store.AddRecent(old))
	require.NoError(t, store.MarkExported(actor(store), photo, "/exports"))
	require.NoError(t, store.SaveRating(actor(store), photo, 4))
	require.NoError(t, store.SaveAIScore(actor(store), &storage.AIScore{PhotoPath: photo, OverallScore: 0.5, Provider: "p"}))
	person, err := store.SaveFaceCluster(actor(store), &storage.FaceCluster{FolderPath: source, Label: "Ann", RepresentativePath: photo, PhotoCount: 1})
	require.NoError(t, err)
	_, err = store.SaveFaceDetection(actor(store), &storage.FaceDetection{PhotoPath: photo, ClusterID: &person})
	require.NoError(t, err)
	require.NoError(t, store.SaveVLMScore(actor(store), storage.VLMScoreRow{PhotoPath: photo, FolderPath: source, Aesthetic: 1}))
	require.NoError(t, store.SaveVLMRanking(actor(store), storage.VLMRankingGroupRow{
		FolderPath: source, GroupLabel: "g", PhotoCount: 1,
		Rankings: []storage.VLMRankingRow{{PhotoPath: photo, Rank: 1}},
	}))
	require.NoError(t, store.RecordTokenUsage(storage.TokenUsageRow{Provider: "p", FolderPath: source, PhotoCount: 1}))

	a.moveImportsAtStartup(t.Context())

	target := filepath.Join(a.Paths.DefaultImports(), "phone")
	moved := filepath.Join(target, "a.jpg")
	assert.FileExists(t, moved)

	selections, err := store.GetSelections(target)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{moved: true}, selections)
	recents, err := store.GetRecents()
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{target, a.Paths.DefaultImports()}, recents)
	exported, err := store.GetExportedInDirectory(target)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{moved: true}, exported)
	ratings, err := store.GetRatingsInDirectory(target)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{moved: 4}, ratings)
	score, err := store.GetAIScore(moved)
	require.NoError(t, err)
	assert.NotNil(t, score)
	people, err := store.GetFaceClusters(target)
	require.NoError(t, err)
	require.Len(t, people, 1)
	assert.Equal(t, moved, people[0].RepresentativePath)
	faces, err := store.GetFaceDetections(moved)
	require.NoError(t, err)
	assert.Len(t, faces, 1)
	vlmScores, err := store.GetVLMScoresForFolder(target)
	require.NoError(t, err)
	require.Len(t, vlmScores, 1)
	assert.Equal(t, moved, vlmScores[0].PhotoPath)
	rankings, err := store.GetVLMRankingsForFolder(target)
	require.NoError(t, err)
	require.Len(t, rankings, 1)
	require.Len(t, rankings[0].Rankings, 1)
	assert.Equal(t, moved, rankings[0].Rankings[0].PhotoPath)

	status, err := a.GetImportsMove()
	require.NoError(t, err)
	assert.Equal(t, []ImportsFolderMove{{From: source, To: target}}, status.Moved)
	assert.Zero(t, status.PendingPhotos)
	assert.Empty(t, status.Problems)
	assert.Equal(t, a.Paths.DefaultImports(), status.TargetDir)

	// The notice stays after a restart until it is dismissed.
	restarted := NewApp(store)
	restarted.Paths = a.Paths
	restarted.settings.current.Store(a.config())
	restarted.moveImportsAtStartup(t.Context())
	status, err = restarted.GetImportsMove()
	require.NoError(t, err)
	assert.Len(t, status.Moved, 1)
	require.NoError(t, restarted.DismissImportsMoveNotice())
	status, err = restarted.GetImportsMove()
	require.NoError(t, err)
	assert.Empty(t, status.Moved)
}

func TestMoveKeepsDuplicateMoves(t *testing.T) {
	tests := []struct {
		name string
		// run leaves the folder as Find Duplicates would.
		run func(t *testing.T, a *App, dir, photo string)
	}{
		{name: "finished move", run: func(t *testing.T, a *App, dir, photo string) {
			_, err := filemove.Together([]string{photo}, dedupe.DuplicatesDirName, &testJournal{store: a.store, dir: dir})
			require.NoError(t, err)
		}},
		{name: "interrupted move", run: func(t *testing.T, a *App, dir, photo string) {
			journal := &testJournal{store: a.store, dir: dir}
			assert.Panics(t, func() {
				_, _ = filemove.Together([]string{photo}, dedupe.DuplicatesDirName, crashJournal{func(original, moved string) {
					_, err := journal.RecordMove(original, moved, 7)
					require.NoError(t, err)
				}})
			})
		}},
		{name: "undo interrupted before it saved its name", run: func(t *testing.T, a *App, dir, photo string) {
			moves, err := filemove.Together([]string{photo}, dedupe.DuplicatesDirName, &testJournal{store: a.store, dir: dir})
			require.NoError(t, err)
			assert.Panics(t, func() { _, _ = filemove.Restore(moves, dedupe.DuplicatesDirName, crashJournal{}) })
		}},
		{name: "undo interrupted after it saved its name", run: func(t *testing.T, a *App, dir, photo string) {
			moves, err := filemove.Together([]string{photo}, dedupe.DuplicatesDirName, &testJournal{store: a.store, dir: dir})
			require.NoError(t, err)
			saved, err := a.store.GetLastDuplicateMoves(dir)
			require.NoError(t, err)
			assert.Panics(t, func() {
				_, _ = filemove.Restore(moves, dedupe.DuplicatesDirName, crashJournal{func(_, restored string) {
					require.NoError(t, a.store.SetDuplicateRestorePath(saved[0].ID, restored))
				}})
			})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newMoveApp(t)
			dir := filepath.Join(a.config().CacheDir, "imports", "phone")
			photo := filepath.Join(dir, "a.jpg")
			writePhoto(t, photo, "photo a")
			require.NoError(t, a.store.SaveRating(actor(a.store), photo, 5))
			tt.run(t, a, dir, photo)

			a.moveImportsAtStartup(t.Context())

			target := filepath.Join(a.Paths.DefaultImports(), "phone")
			_, err := a.moves.UndoDuplicateMove(context.Background(), target)
			require.NoError(t, err)
			content, err := os.ReadFile(filepath.Join(target, "a.jpg"))
			require.NoError(t, err)
			assert.Equal(t, "photo a", string(content))
			entries, err := os.ReadDir(target)
			require.NoError(t, err)
			require.Len(t, entries, 1, "no placeholder or numbered copy is left")
			ratings, err := a.store.GetRatingsInDirectory(target)
			require.NoError(t, err)
			assert.Equal(t, map[string]int{filepath.Join(target, "a.jpg"): 5}, ratings)
		})
	}
}

func TestStartupLeavesRealFoldersAlone(t *testing.T) {
	a := newMoveApp(t)
	// Nothing to do: the imports folder is not created.
	a.moveImportsAtStartup(t.Context())
	a.clearImportSources(t.Context())
	wantMissing(t, a.Paths.Pictures)

	// An App that main did not set up moves nothing.
	a.Paths = paths.Layout{}
	mover, err := a.importsMover()
	assert.NoError(t, err)
	assert.Nil(t, mover)
}

func TestImportsMoveWhileBusy(t *testing.T) {
	a := newMoveApp(t)
	writePhoto(t, filepath.Join(a.config().CacheDir, "imports", "phone", "a.jpg"), "photo a")

	a.importsMu.Lock()
	a.moveImportsAtStartup(t.Context())
	assert.ErrorIs(t, a.MoveImports(), errImportsBusy)
	a.importsMu.Unlock()
	status, err := a.GetImportsMove()
	require.NoError(t, err)
	assert.Equal(t, 1, status.PendingPhotos)
	assert.Equal(t, int64(7), status.PendingBytes)
	assert.NoError(t, a.CancelImportsMove())
}

// TestMoveImportsAcrossDisks needs a second file system, so that renaming fails
// for real.
func TestMoveImportsAcrossDisks(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs a second file system")
	}
	other, err := os.MkdirTemp(filepath.Join(string(filepath.Separator), "dev", "shm"), "cullsnap-test-")
	if err != nil {
		t.Skip("needs a second file system:", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(other) })
	a := newMoveApp(t)
	changeConfig(a, func(cfg *AppConfig) { cfg.CacheDir = other })
	source := filepath.Join(other, "imports", "phone")
	writePhoto(t, filepath.Join(source, "a.jpg"), "photo a")

	a.moveImportsAtStartup(t.Context())
	status, err := a.GetImportsMove()
	require.NoError(t, err)
	if status.PendingPhotos == 0 {
		t.Skip("the temporary folder is on the same file system")
	}
	assert.Empty(t, status.Moved)
	assert.FileExists(t, filepath.Join(source, "a.jpg"))

	var events []string
	a.work.SetEmitter(func(name string, _ ...any) { events = append(events, name) })
	require.NoError(t, a.MoveImports())
	assert.Contains(t, events, "imports-move-progress")
	assert.Equal(t, "imports-moved", events[len(events)-1])
	target := filepath.Join(a.Paths.DefaultImports(), "phone")
	assert.FileExists(t, filepath.Join(target, "a.jpg"))
	wantMissing(t, source)
	status, err = a.GetImportsMove()
	require.NoError(t, err)
	assert.Equal(t, []ImportsFolderMove{{From: source, To: target}}, status.Moved)
	assert.Zero(t, status.PendingPhotos)
	assert.Empty(t, status.Problems)
	assert.False(t, status.Running)
}

func TestStartupAsksBeforeMovingToSyncedFolder(t *testing.T) {
	a := newMoveApp(t)
	source := filepath.Join(a.config().CacheDir, "imports", "phone")
	writePhoto(t, filepath.Join(source, "a.jpg"), "photo a")
	t.Setenv("OneDrive", a.Paths.Pictures)

	a.moveImportsAtStartup(t.Context())
	status, err := a.GetImportsMove()
	require.NoError(t, err)
	assert.Equal(t, 1, status.PendingPhotos)
	assert.Equal(t, "OneDrive", status.SyncProvider)
	assert.Empty(t, status.Moved)
	assert.FileExists(t, filepath.Join(source, "a.jpg"))

	require.NoError(t, a.MoveImports())
	assert.FileExists(t, filepath.Join(a.Paths.DefaultImports(), "phone", "a.jpg"))
	assert.NoFileExists(t, filepath.Join(source, "a.jpg"))
}

func TestRedirectedAppLeavesOtherFoldersAlone(t *testing.T) {
	a := newMoveApp(t)
	t.Setenv(paths.DataDirEnv, filepath.Dir(a.Paths.Cache))
	other := t.TempDir()
	changeConfig(a, func(cfg *AppConfig) { cfg.CacheDir = other })
	photo := filepath.Join(other, "imports", "phone", "a.jpg")
	writePhoto(t, photo, "a real photo")
	inside := filepath.Join(a.Paths.Thumbs(), "imports", "camera", "b.jpg")
	writePhoto(t, inside, "a test photo")

	a.moveImportsAtStartup(t.Context())
	assert.FileExists(t, photo)
	assert.NoFileExists(t, inside)

	writePhoto(t, inside, "a test photo")
	changeConfig(a, func(cfg *AppConfig) { cfg.ImportsDir = makeDir(t, other, "CullSnap Imports") })
	a.moveImportsAtStartup(t.Context())
	assert.FileExists(t, inside)
}

func TestNoMoveDuringAnAnalysis(t *testing.T) {
	a := newMoveApp(t)
	photo := filepath.Join(a.config().CacheDir, "imports", "phone", "a.jpg")
	writePhoto(t, photo, "photo a")
	a.analysesRunning.Add(1)
	assert.ErrorContains(t, a.MoveImports(), "being analyzed")
	assert.FileExists(t, photo)
	a.analysesRunning.Add(-1)

	a.importsMove.copying.Store(true)
	assert.ErrorIs(t, a.countAnalysis(), errMovingImports)
	assert.Zero(t, a.analysesRunning.Load())
	a.importsMove.copying.Store(false)
	assert.NoError(t, a.countAnalysis())
	assert.Equal(t, int32(1), a.analysesRunning.Load())
}

// A copied real database can hold moves that did not finish.
func TestRedirectedAppLeavesUnfinishedMovesAlone(t *testing.T) {
	for _, state := range []imports.State{imports.StatePlanned, imports.StateCopied, imports.StateRecorded} {
		for _, outside := range []string{"both", "source", "target"} {
			t.Run(string(state)+"/"+outside, func(t *testing.T) {
				a := newMoveApp(t)
				t.Setenv(paths.DataDirEnv, filepath.Dir(a.Paths.Cache))
				inside := filepath.Join(a.Paths.Thumbs(), "imports", "camera", "b.jpg")
				writePhoto(t, inside, "a test photo")
				realFolder := t.TempDir()
				source := filepath.Join(a.Paths.Thumbs(), "imports", "phone")
				target := filepath.Join(a.Paths.DefaultImports(), "phone")
				if outside != "target" {
					source = filepath.Join(realFolder, "imports", "phone")
				}
				if outside != "source" {
					target = filepath.Join(realFolder, "Pictures", "phone")
				}
				writePhoto(t, filepath.Join(source, "a.jpg"), "photo a")
				id, err := a.store.Plan(source, target)
				require.NoError(t, err)
				if state != imports.StatePlanned {
					writePhoto(t, filepath.Join(target, "a.jpg"), "photo a")
					require.NoError(t, a.store.MarkCopied(id))
				}
				if state == imports.StateRecorded {
					require.NoError(t, a.store.Commit(id))
				}
				before, err := a.store.Pending()
				require.NoError(t, err)

				a.moveImportsAtStartup(t.Context())
				a.clearImportSources(t.Context())
				assert.Error(t, a.MoveImports())

				assert.FileExists(t, filepath.Join(source, "a.jpg"))
				assert.FileExists(t, inside)
				if state == imports.StatePlanned {
					assert.NoDirExists(t, target)
				}
				after, err := a.store.Pending()
				require.NoError(t, err)
				assert.Equal(t, before, after)
			})
		}
	}
}

// A rating call that has not returned may still write into a folder that the move
// reads or writes.
func TestImportsStayWhileADriveDoesNotAnswer(t *testing.T) {
	tests := []struct {
		name string
		// slow returns the folder of the photo whose rating call hangs.
		slow func(t *testing.T, a *App) string
	}{
		{name: "in the imports folder", slow: func(_ *testing.T, a *App) string {
			return filepath.Join(a.Paths.DefaultImports(), "card")
		}},
		// The rating files leave the current cache folder alone, so a call can only
		// hang in an old folder that was the cache once.
		{name: "in a folder to be moved", slow: func(t *testing.T, a *App) string {
			layout, err := a.layout()
			require.NoError(t, err)
			cfg := *a.config()
			cfg.CacheDir = t.TempDir()
			a.settings.current.Store(&cfg)
			return filepath.Join(layout.Thumbs(), "imports", "card")
		}},
		{name: "in the folder of an unfinished move", slow: func(t *testing.T, a *App) string {
			dir := filepath.Join(t.TempDir(), "imports", "card")
			_, err := a.store.Plan(dir, filepath.Join(a.Paths.DefaultImports(), "card"))
			require.NoError(t, err)
			return dir
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newMoveApp(t)
			cfg := *a.config()
			cfg.RatingsInXMP = true
			a.settings.current.Store(&cfg)
			release := make(chan struct{})
			deps := a.ratingsDeps()
			deps.Delay, deps.Timeout = time.Hour, 50*time.Millisecond
			deps.BeforeSync = func(string) { <-release }
			a.ratings = ratings.New(deps)

			dir := tt.slow(t, a)
			slow := filepath.Join(dir, "b.jpg")
			writePhoto(t, slow, "photo b")
			require.NoError(t, a.SetPhotoRating(slow, 4))
			a.syncForTest(nil)
			require.True(t, a.ratings.DriveStalled(dir))

			source := filepath.Join(a.config().CacheDir, "imports", "phone")
			photo := filepath.Join(source, "a.jpg")
			writePhoto(t, photo, "photo a")
			a.moveImportsAtStartup(t.Context())
			assert.FileExists(t, photo)
			require.ErrorIs(t, a.MoveImports(), ratings.ErrDriveNotAnswering)
			assert.FileExists(t, photo)

			close(release)
			require.Eventually(t, func() bool { return !a.ratings.DriveStalled(dir) }, 5*time.Second, 10*time.Millisecond)
			// The short timeout holds for the real write too, so a slow computer can
			// stall once more.
			require.Eventually(t, func() bool {
				err := a.MoveImports()
				if !errors.Is(err, ratings.ErrDriveNotAnswering) {
					assert.NoError(t, err)
					return true
				}
				return false
			}, 10*time.Second, 10*time.Millisecond)
			assert.FileExists(t, filepath.Join(a.Paths.DefaultImports(), "phone", "a.jpg"))
		})
	}
}
