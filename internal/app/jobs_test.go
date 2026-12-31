package app

import (
	"context"
	"cullsnap/internal/cloudsource"
	"cullsnap/internal/export"
	"cullsnap/internal/jobs"
	"cullsnap/internal/model"
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"cullsnap/internal/vlm"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lastJob returns the newest job of a kind, which must have ended.
func lastJob(t *testing.T, a *App, kind string) jobs.Job {
	t.Helper()
	list := a.GetJobs()
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Kind == kind {
			require.NotZero(t, list[i].Ended, "the %s job is still running", kind)
			return list[i]
		}
	}
	t.Fatalf("no %s job in %+v", kind, list)
	return jobs.Job{}
}

func TestJobsOfAFolder(t *testing.T) {
	a, _ := newRunningApp(t)
	folder := scanFolder(t, 3)

	photos, err := a.ScanDirectory(folder, "1")
	require.NoError(t, err)
	scan := lastJob(t, a, jobScan)
	assert.Equal(t, jobs.Done, scan.State)
	assert.Equal(t, folder, scan.Dir)
	assert.Equal(t, int64(4), scan.Done)

	_, err = a.PreloadThumbnails(folder)
	require.NoError(t, err)
	assert.Equal(t, jobs.Done, lastJob(t, a, jobThumbnails).State)

	_, err = a.PreloadThumbnailsForPhotos(photos)
	require.NoError(t, err)
	thumbs := lastJob(t, a, jobThumbnails)
	assert.Equal(t, jobs.Done, thumbs.State)
	assert.Equal(t, folder, thumbs.Dir)

	result, err := a.ExportPhotos(photos, t.TempDir(), "picks")
	require.NoError(t, err)
	require.Empty(t, result.Failures)
	export := lastJob(t, a, jobExport)
	assert.Equal(t, jobs.Done, export.State)
	assert.Equal(t, folder, export.Dir)
	assert.Equal(t, int64(4), export.Done)
	assert.Equal(t, int64(4), export.Total)

	// A file that is gone fails the job, although the export itself worked.
	require.NoError(t, os.Remove(photos[0].Path))
	result, err = a.ExportPhotos(photos, t.TempDir(), "again")
	require.NoError(t, err)
	require.Len(t, result.Failures, 1)
	export = lastJob(t, a, jobExport)
	assert.Equal(t, jobs.Partial, export.State)
	assert.Equal(t, "1 photo could not be exported.", export.Message)

	// With nothing exported, the job has failed.
	result, err = a.ExportPhotos(photos[:1], t.TempDir(), "none")
	require.NoError(t, err)
	require.Len(t, result.Failures, 1)
	assert.Equal(t, jobs.Failed, lastJob(t, a, jobExport).State)
}

func TestJobsOfSimilarShots(t *testing.T) {
	a, _ := newRunningApp(t)
	folder := newDuplicatesFolder(t)

	res, err := a.FindDuplicates(folder, 8)
	require.NoError(t, err)
	search := lastJob(t, a, jobDuplicates)
	assert.Equal(t, jobs.Done, search.State)
	assert.Equal(t, folder, search.Dir)

	_, err = a.MoveDuplicates(folder, proposedPaths(res))
	require.NoError(t, err)
	assert.Equal(t, jobs.Done, lastJob(t, a, jobDuplicateMove).State)

	_, err = a.UndoDuplicateMove(folder)
	require.NoError(t, err)
	assert.Equal(t, jobs.Done, lastJob(t, a, jobDuplicateUndo).State)

	// A refused move leaves a failed job and nothing running.
	_, err = a.MoveDuplicates(folder, nil)
	require.Error(t, err)
	assert.Equal(t, jobs.Failed, lastJob(t, a, jobDuplicateMove).State)
}

func TestJobsOfAnAnalysis(t *testing.T) {
	tests := []struct {
		name    string
		onPhoto func(a *App) error
		state   jobs.State
	}{
		{name: "success", state: jobs.Done, onPhoto: func(*App) error { return nil }},
		{name: "stopped from the list", state: jobs.Cancelled, onPhoto: func(a *App) error {
			list := a.GetJobs()
			a.StopJob(list[len(list)-1].ID)
			return context.Canceled
		}},
		{name: "engine stopped", state: jobs.Partial, onPhoto: func(*App) error { return vlm.ErrEngineStopped }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			describer := &fakeDescriber{}
			a, folder, _, _ := newDescribingApp(t, describer, 2)
			a.vlmHWProfile.Tier = vlm.TierBasic
			describer.onPhoto = func() error { return tt.onPhoto(a) }

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			job := a.jobs.Start(jobAnalysis, folder, unitPhotos, cancel)
			ctx = context.WithValue(ctx, analysisJobKey{}, job)
			func() {
				defer job.Finish(ctx, nil)
				a.runAIAnalysisPipeline(ctx, folder)
			}()

			got := lastJob(t, a, jobAnalysis)
			assert.Equal(t, tt.state, got.State, got.Message)
			assert.Positive(t, describer.requests, "the engine was not asked")
			if tt.state != jobs.Cancelled {
				assert.Equal(t, int64(2), got.Total)
				assert.Equal(t, got.Total, got.Done, "a finished analysis has done every photo")
			}
		})
	}
}

func TestJobsOfAnAnalysisThatCannotStart(t *testing.T) {
	describer := &fakeDescriber{}
	a, folder, _, _ := newDescribingApp(t, describer, 0)
	job := a.jobs.Start(jobAnalysis, folder, unitPhotos, nil)
	ctx := context.WithValue(t.Context(), analysisJobKey{}, job)
	a.runAIAnalysisPipeline(ctx, folder)
	got := lastJob(t, a, jobAnalysis)
	assert.Equal(t, jobs.Failed, got.State)
	assert.Equal(t, "No photos found in this folder", got.Message)
}

func TestJobsOfAnImport(t *testing.T) {
	tests := []struct {
		name  string
		do    func(a *App, ctx context.Context) (int, error)
		state jobs.State
	}{
		{name: "success", state: jobs.Done, do: func(*App, context.Context) (int, error) { return 3, nil }},
		{name: "failure", state: jobs.Failed, do: func(*App, context.Context) (int, error) {
			return 1, errors.New("card removed")
		}},
		{name: "stopped from the list", state: jobs.Cancelled, do: func(a *App, ctx context.Context) (int, error) {
			a.StopJob(a.GetJobs()[0].ID)
			return 1, ctx.Err()
		}},
		{name: "cancelled by the window", state: jobs.Cancelled, do: func(a *App, ctx context.Context) (int, error) {
			err := a.CancelImport("S1")
			return 1, errors.Join(err, ctx.Err())
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := newImportRun(t)
			fakeImport(t, func(ctx context.Context) (int, error) { return tt.do(run.app, ctx) })
			_, _ = run.start("S1")
			assert.Equal(t, tt.state, lastJob(t, run.app, jobImport).State)
		})
	}
}

func TestJobsOfTheImportsMove(t *testing.T) {
	a := newMoveApp(t)
	require.NoError(t, a.MoveImports())
	assert.Equal(t, jobs.Done, lastJob(t, a, jobImportsMove).State)
}

func TestJobsAfterQuitting(t *testing.T) {
	a, _ := newRunningApp(t)
	folder := scanFolder(t, 3)
	a.cancel()

	_, _ = a.ScanDirectory(folder, "1")
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobScan).State)
	_, _ = a.PreloadThumbnails(folder)
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobThumbnails).State)
	_, _ = a.ExportPhotos([]model.Photo{{Path: filepath.Join(folder, "000.jpg")}}, t.TempDir(), "picks")
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobExport).State)
	_, _ = a.FindDuplicates(folder, 8)
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobDuplicates).State)
}

func TestJobsAreSentToTheWindow(t *testing.T) {
	a, events := newRunningApp(t)
	watchJobs(a)
	a.jobs.Start(jobExport, "", unitPhotos, nil).End(nil)
	assert.Eventually(t, func() bool {
		for _, name := range events() {
			if name == jobsEvent {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)
}

func TestPhotosDir(t *testing.T) {
	root := t.TempDir()
	at := func(parts ...string) model.Photo {
		return model.Photo{Path: filepath.Join(append([]string{root}, parts...)...)}
	}
	tests := []struct {
		name   string
		photos []model.Photo
		want   string
	}{
		{name: "none"},
		{name: "one folder", photos: []model.Photo{at("a.jpg"), at("b.jpg")}, want: root},
		{name: "a subfolder first", photos: []model.Photo{at("sub", "a.jpg"), at("b.jpg")}, want: root},
		{name: "two subfolders", photos: []model.Photo{at("one", "a.jpg"), at("two", "b.jpg")}, want: root},
		{name: "names that start with dots", photos: []model.Photo{at("a.jpg"), at("..b.jpg")}, want: root},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, photosDir(tt.photos))
		})
	}
}

// fakeCloud is an album with one photo that download copies.
type fakeCloud struct {
	cloudsource.CloudSource
	download func(ctx context.Context, path string) error
}

func (fakeCloud) ID() string { return "fake" }

func (fakeCloud) ListMediaInAlbum(context.Context, string) ([]cloudsource.RemoteMedia, error) {
	return []cloudsource.RemoteMedia{{ID: "1", Filename: "a.jpg"}}, nil
}

func (f fakeCloud) Download(ctx context.Context, _ cloudsource.RemoteMedia, path string, _ func(int64, int64)) error {
	return f.download(ctx, path)
}

func TestJobsOfACloudDownload(t *testing.T) {
	tests := []struct {
		name     string
		download func(a *App, ctx context.Context, path string) error
		state    jobs.State
	}{
		{name: "success", state: jobs.Done, download: func(_ *App, _ context.Context, path string) error {
			return os.WriteFile(path, []byte("x"), 0o600)
		}},
		{name: "a photo fails", state: jobs.Failed, download: func(*App, context.Context, string) error {
			return errors.New("gone")
		}},
		{name: "stopped from the list", state: jobs.Cancelled, download: func(a *App, ctx context.Context, _ string) error {
			a.StopJob(a.GetJobs()[0].ID)
			return ctx.Err()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := newRunningApp(t)
			a.cloudRegistry = cloudsource.NewRegistry()
			a.cloudRegistry.Register(fakeCloud{download: func(ctx context.Context, path string) error {
				return tt.download(a, ctx, path)
			}})
			a.mirrorManager = cloudsource.NewMirrorManager(t.TempDir(), a.store, 100, 1)
			a.mirrorCancels = make(map[string]context.CancelFunc)
			a.OnAllowDir = func(string) {}

			_, _ = a.MirrorCloudAlbum("fake", "album", "Album")
			got := lastJob(t, a, jobCloudDownload)
			assert.Equal(t, tt.state, got.State, got.Message)
		})
	}
}

func TestJobsOfModelDownloadsCutShort(t *testing.T) {
	a := newVLMTestApp(t)
	a.Paths = paths.Layout{Runtime: t.TempDir()} // never the real data folders
	a.ctx, a.cancel = context.WithCancel(t.Context())
	a.registry = scoring.NewRegistry()
	a.cancel()

	require.Error(t, a.DownloadAIModels())
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobAIModels).State)
	require.Error(t, a.DownloadVLMModel(testVLMModel))
	assert.Equal(t, jobs.Cancelled, lastJob(t, a, jobVLMModel).State)
}

// Settings that an earlier version saved have no export options, which must not turn
// the companions off.
func TestExportOptions(t *testing.T) {
	a, _ := newRunningApp(t)
	assert.Equal(t, export.Options{Sidecars: true, LiveVideo: true}, a.exportOptions(), "before the settings are loaded")

	require.NoError(t, a.store.SetConfig("maxConnections", "10"))
	cfg := a.loadOrInitConfig("")
	assert.True(t, cfg.ExportSidecars)
	assert.True(t, cfg.ExportLiveVideo)
	assert.False(t, cfg.ExportRAW)

	cfg.ExportSidecars, cfg.ExportRAW = false, true
	require.NoError(t, a.persistConfig(cfg))
	cfg = a.loadOrInitConfig("")
	assert.False(t, cfg.ExportSidecars)
	assert.True(t, cfg.ExportLiveVideo)
	assert.True(t, cfg.ExportRAW)
}

// The estimate has to match what the export then writes.
func TestEstimateExport(t *testing.T) {
	a, _ := newRunningApp(t)
	src := t.TempDir()
	for _, name := range []string{"a.jpg", "a.cr3", "a.xmp", "a.jpg.xmp", "b.mp4", "b.xmp"} {
		require.NoError(t, os.WriteFile(filepath.Join(src, name), []byte(name), 0o600))
	}
	photos := []model.Photo{{Path: filepath.Join(src, "a.jpg")}, {Path: filepath.Join(src, "b.mp4")}}

	estimate, err := a.EstimateExport([]string{photos[0].Path, photos[1].Path}, export.Options{Sidecars: true, RAW: true})
	require.NoError(t, err)
	assert.Equal(t, model.ExportContents{
		Picked:   model.ExportCount{Files: 2, Bytes: 10},
		Sidecars: model.ExportCount{Files: 3, Bytes: 19},
		RAWs:     model.ExportCount{Files: 1, Bytes: 5},
	}, estimate)

	cfg := *a.config()
	cfg.ExportRAW = true
	a.settings.current.Store(&cfg)
	result, err := a.ExportPhotos(photos, t.TempDir(), "out")
	require.NoError(t, err)
	assert.Equal(t, estimate, result.Contents)
}

// A stopped download returns no error, and counts only what is really there.
func TestCloudDownloadResultSaysStoppedAndCounts(t *testing.T) {
	a, _ := newRunningApp(t)
	var sent map[string]interface{}
	a.emitEvent = func(name string, data ...any) {
		if name == "cloud-download-result" {
			sent, _ = data[0].(map[string]interface{})
		}
	}
	a.cloudRegistry = cloudsource.NewRegistry()
	stop := true
	a.cloudRegistry.Register(fakeCloud{download: func(ctx context.Context, path string) error {
		if stop {
			a.StopJob(a.GetJobs()[0].ID)
			return ctx.Err()
		}
		return os.WriteFile(path, []byte("x"), 0o600)
	}})
	a.mirrorManager = cloudsource.NewMirrorManager(t.TempDir(), a.store, 100, 1)
	a.mirrorCancels = make(map[string]context.CancelFunc)
	a.OnAllowDir = func(string) {}

	result := func() map[string]interface{} {
		t.Helper()
		_, err := a.MirrorCloudAlbum("fake", "album", "Album")
		require.NoError(t, err)
		return sent
	}

	assert.Equal(t, true, result()["stopped"])
	stop = false
	first := result()
	assert.Equal(t, false, first["stopped"])
	assert.Equal(t, first["total"], first["succeeded"])
	again := result()
	assert.Equal(t, 0, again["succeeded"])
	assert.Equal(t, again["total"], again["skipped"])
}
