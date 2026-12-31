package app

import (
	"cullsnap/internal/jobs"
	"cullsnap/internal/paths"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/vlm"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A paused analysis that is continued has to end with what a run without a pause
// gives, and may not leave a job running, whatever step the pause came in.
func TestPauseAndContinueAnalysis(t *testing.T) {
	if !scoring.LocalInferenceSupported {
		t.Skip("photos cannot be analyzed on this system")
	}
	const photos = 5
	for _, stage := range []string{"scoring", "describing", "ranking"} {
		t.Run(stage, func(t *testing.T) {
			describer := &fakeDescriber{onPhoto: func() error { return nil }}
			a, folder, _, _ := newDescribingApp(t, describer, photos)
			a.emitEvent = func(string, ...any) {}
			a.vlmHWProfile.Tier = vlm.TierPower

			// pause asks once, from inside the step, as the button in Activity does.
			var armed atomic.Bool
			pause := func() {
				if armed.CompareAndSwap(true, false) {
					list := a.GetJobs()
					a.PauseJob(list[len(list)-1].ID)
				}
			}
			a.registry.Register(&failingModel{
				fakeModel: fakeModel{name: "quality", available: true},
				category:  scoring.CategoryQuality,
				fail: func() error {
					if stage == "scoring" {
						pause()
					}
					return nil
				},
			})
			// An analysis only starts with a face detector as well.
			a.registry.Register(&failingModel{fakeModel: fakeModel{name: "detector", available: true}, category: scoring.CategoryDetection})
			a.Paths = paths.Layout{Runtime: t.TempDir()} // never the real data folders
			require.NoError(t, os.MkdirAll(filepath.Join(a.Paths.Runtime, "models"), 0o700))
			require.NoError(t, a.SetAIScoringEnabled(true))
			describer.onPhoto = func() error {
				if stage == "describing" && describer.requests == 2 {
					pause()
				}
				return nil
			}
			run := func(want jobs.State) {
				t.Helper()
				require.NoError(t, a.RunAIAnalysis(folder))
				require.Eventually(t, func() bool { return a.analysesRunning.Load() == 0 }, time.Minute, time.Millisecond)
				for _, job := range a.GetJobs() {
					require.NotZero(t, job.Ended, "a job is still running: %+v", job)
				}
				require.Equal(t, want, lastJob(t, a, jobAnalysis).State)
			}

			if stage == "ranking" {
				// Ranking needs two photos of one person.
				run(jobs.Done)
				for _, name := range []string{"1.png", "2.png"} {
					_, err := a.store.SaveFaceDetection(&storage.FaceDetection{
						PhotoPath: filepath.Join(folder, name), Embedding: float32SliceToBytes(personVector(0)),
					})
					require.NoError(t, err)
				}
				describer.onRank = pause
			}
			armed.Store(true)
			run(jobs.Paused)
			require.False(t, armed.Load(), "the pause came in the step")
			if stage == "scoring" {
				// Activity says where the run was paused: at what is saved, of the folder.
				saved, err := a.store.GetAIScoresForFolder(folder)
				require.NoError(t, err)
				paused := lastJob(t, a, jobAnalysis)
				assert.EqualValues(t, len(saved), paused.Done)
				assert.EqualValues(t, photos, paused.Total)
			}
			run(jobs.Done)

			scores, err := a.store.GetAIScoresForFolder(folder)
			require.NoError(t, err)
			assert.Len(t, scores, photos)
			described, err := a.store.GetVLMScoresForFolder(folder)
			require.NoError(t, err)
			assert.Len(t, described, photos)
			if stage == "ranking" {
				rankings, err := a.GetVLMRankingsForFolder(folder)
				require.NoError(t, err)
				require.Len(t, rankings, 1)
				assert.Len(t, rankings[0].Rankings, 2)
			}
		})
	}
}
