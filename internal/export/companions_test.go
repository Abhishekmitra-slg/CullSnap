package export

import (
	"context"
	"cullsnap/internal/model"
	"cullsnap/internal/shots/shotstest"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var taken = time.Date(2019, 6, 15, 10, 30, 20, 0, time.UTC)

// put creates the files of a test, each with its name as content unless given.
func put(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		writeFile(t, path, name)
		require.NoError(t, os.Chtimes(path, taken, taken))
	}
}

func putLive(t *testing.T, dir, name string) {
	t.Helper()
	still := filepath.Join(dir, name+".JPG")
	video := filepath.Join(dir, name+".MOV")
	require.NoError(t, os.WriteFile(still, shotstest.LiveJPEG(t, shotstest.LiveID), 0o600))
	require.NoError(t, os.WriteFile(video, shotstest.LiveMOV(shotstest.LiveID, nil), 0o600))
}

// snapshot records the content and date of every file below dir.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files[path] = fmt.Sprintf("%v %x", info.ModTime().UnixNano(), content)
		return nil
	}))
	return files
}

func picks(dir string, names ...string) []model.Photo {
	photos := make([]model.Photo, 0, len(names))
	for _, name := range names {
		photos = append(photos, model.Photo{Path: filepath.Join(dir, name)})
	}
	return photos
}

// export runs an export and checks that it left the sources untouched.
func export(t *testing.T, src string, photos []model.Photo, dest string, options Options) model.ExportResult {
	t.Helper()
	before := snapshot(t, src)
	result, err := Shots(t.Context(), photos, dest, options, nil)
	require.NoError(t, err)
	assert.Equal(t, before, snapshot(t, src), "the source files changed")
	return result
}

func TestShots_Options(t *testing.T) {
	src := t.TempDir()
	put(t, src, "pair.CR3", "pair.JPG", "pair.xmp", "pair.CR3.xmp", "pair.JPG.xmp", "plain.jpg", "plain.xmp", "other.jpg", "other.xmp")
	putLive(t, src, "live")
	put(t, src, "live.xmp", "live.MOV.xmp")

	for _, sidecars := range []bool{false, true} {
		for _, live := range []bool{false, true} {
			for _, withRAW := range []bool{false, true} {
				options := Options{Sidecars: sidecars, LiveVideo: live, RAW: withRAW}
				t.Run(fmt.Sprintf("%+v", options), func(t *testing.T) {
					want := []string{"pair.JPG", "plain.jpg", "live.JPG"}
					if sidecars {
						want = append(want, "pair.JPG.xmp", "plain.xmp", "live.xmp")
					}
					if live {
						want = append(want, "live.MOV")
						if sidecars {
							want = append(want, "live.MOV.xmp")
						}
					}
					if withRAW {
						want = append(want, "pair.CR3")
						if sidecars {
							want = append(want, "pair.xmp", "pair.CR3.xmp")
						}
					}
					dest := t.TempDir()
					result := export(t, src, picks(src, "pair.JPG", "plain.jpg", "live.JPG"), dest, options)
					assert.Empty(t, result.Failures)
					assert.Len(t, result.Exported, 3)
					assert.ElementsMatch(t, want, destNames(t, dest))
				})
			}
		}
	}
}

func TestShots_PickedRAW(t *testing.T) {
	src := t.TempDir()
	put(t, src, "a.CR3", "a.JPG", "a.xmp", "a.CR3.xmp", "a.JPG.xmp")

	t.Run("alone", func(t *testing.T) {
		dest := t.TempDir()
		export(t, src, picks(src, "a.CR3"), dest, DefaultOptions())
		assert.ElementsMatch(t, []string{"a.CR3", "a.xmp", "a.CR3.xmp"}, destNames(t, dest))
	})
	t.Run("with its JPEG, each copied once", func(t *testing.T) {
		dest := t.TempDir()
		result := export(t, src, picks(src, "a.CR3", "a.JPG", "a.JPG"), dest, Options{Sidecars: true, RAW: true})
		assert.ElementsMatch(t, []string{"a.CR3", "a.JPG", "a.xmp", "a.CR3.xmp", "a.JPG.xmp"}, destNames(t, dest))
		assert.Len(t, result.Exported, 2)
	})
}

func TestShots_Videos(t *testing.T) {
	src := t.TempDir()
	putLive(t, src, "live")
	put(t, src, "live.MOV.xmp", "clip.mp4", "clip.xmp", "clip.mp4.xmp")

	t.Run("plain video with both edit file names", func(t *testing.T) {
		dest := t.TempDir()
		export(t, src, picks(src, "clip.mp4"), dest, DefaultOptions())
		assert.ElementsMatch(t, []string{"clip.mp4", "clip.xmp", "clip.mp4.xmp"}, destNames(t, dest))
	})
	t.Run("video and photo of a Live Photo both picked", func(t *testing.T) {
		dest := t.TempDir()
		result := export(t, src, picks(src, "live.MOV", "live.JPG"), dest, DefaultOptions())
		assert.ElementsMatch(t, []string{"live.JPG", "live.MOV", "live.MOV.xmp"}, destNames(t, dest))
		assert.Len(t, result.Exported, 2)
	})
	t.Run("video of a Live Photo alone", func(t *testing.T) {
		dest := t.TempDir()
		export(t, src, picks(src, "live.MOV"), dest, DefaultOptions())
		assert.ElementsMatch(t, []string{"live.MOV", "live.MOV.xmp"}, destNames(t, dest))
	})
}

func TestShots_TakenNameNumbersTheWholeShot(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	put(t, src, "IMG_1.CR3", "IMG_1.xmp", "IMG_1.CR3.xmp")
	writeFile(t, filepath.Join(dest, "IMG_1.xmp"), "already there")

	export(t, src, picks(src, "IMG_1.CR3"), dest, DefaultOptions())

	assert.ElementsMatch(t, []string{"IMG_1.xmp", "IMG_1_1.CR3", "IMG_1_1.xmp", "IMG_1_1.CR3.xmp"}, destNames(t, dest))
	kept, err := os.ReadFile(filepath.Join(dest, "IMG_1.xmp"))
	require.NoError(t, err)
	assert.Equal(t, "already there", string(kept))
	info, err := os.Stat(filepath.Join(dest, "IMG_1_1.xmp"))
	require.NoError(t, err)
	assert.True(t, info.ModTime().Equal(taken), "date of a companion")
}

func TestShots_SameNamesInTwoFolders(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	put(t, src, "one/a.jpg", "one/a.xmp", "two/a.jpg", "two/a.xmp")

	export(t, src, picks(src, "one/a.jpg", "two/a.jpg"), dest, DefaultOptions())

	assert.ElementsMatch(t, []string{"a.jpg", "a.xmp", "a_1.jpg", "a_1.xmp"}, destNames(t, dest))
	edits, err := os.ReadFile(filepath.Join(dest, "a_1.xmp"))
	require.NoError(t, err)
	assert.Equal(t, "two/a.xmp", string(edits))
}

func TestShots_AllOrNone(t *testing.T) {
	// failingCopy makes the copy of the given file of the export fail, as a full drive would.
	failingCopy := func(t *testing.T, fail int) {
		t.Helper()
		calls := 0
		copyData = func(dst io.Writer, src io.Reader) (int64, error) {
			if calls++; calls == fail {
				return 0, syscall.ENOSPC
			}
			return io.Copy(dst, src)
		}
		t.Cleanup(func() { copyData = io.Copy })
	}

	t.Run("destination fills up", func(t *testing.T) {
		src, dest := t.TempDir(), t.TempDir()
		put(t, src, "a.jpg", "a.xmp", "b.jpg")
		failingCopy(t, 2)

		result := export(t, src, picks(src, "a.jpg", "b.jpg"), dest, DefaultOptions())

		require.Len(t, result.Failures, 1)
		assert.Equal(t, filepath.Join(src, "a.jpg"), result.Failures[0].Path)
		assert.True(t, strings.HasPrefix(result.Failures[0].Reason, "a.xmp could not be copied"), result.Failures[0].Reason)
		assert.Equal(t, []string{"b.jpg"}, destNames(t, dest))
	})

	t.Run("companion that cannot be read", func(t *testing.T) {
		src, dest := t.TempDir(), t.TempDir()
		put(t, src, "a.jpg", "b.jpg")
		// A link to nothing, as for edits kept on a drive that is not there.
		if err := os.Symlink(filepath.Join(src, "gone"), filepath.Join(src, "a.xmp")); err != nil {
			t.Skip("links cannot be created here:", err)
		}

		result, err := Shots(t.Context(), picks(src, "a.jpg", "b.jpg"), dest, DefaultOptions(), nil)

		require.NoError(t, err)
		require.Len(t, result.Failures, 1)
		assert.Contains(t, result.Failures[0].Reason, "a.xmp")
		assert.Equal(t, []string{"b.jpg"}, destNames(t, dest))
	})

	t.Run("folder that cannot be listed", func(t *testing.T) {
		src, dest := t.TempDir(), t.TempDir()
		result, err := Shots(t.Context(), picks(src, "unplugged/a.jpg"), dest, DefaultOptions(), nil)
		require.NoError(t, err)
		require.Len(t, result.Failures, 1)
		assert.Contains(t, result.Failures[0].Reason, "failed to look for the files")
		assert.Empty(t, destNames(t, dest))
	})
}

func TestShots_Cancelled(t *testing.T) {
	tests := []struct {
		name   string
		during int // the copy during which the export is stopped
		want   []string
	}{
		{name: "in the middle of a shot, which then does not arrive", during: 1, want: []string{}},
		{name: "on the last file of a shot, which arrives whole", during: 2, want: []string{"a.jpg", "a.xmp"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, dest := t.TempDir(), t.TempDir()
			put(t, src, "a.jpg", "a.xmp", "b.jpg")
			ctx, cancel := context.WithCancel(t.Context())
			calls := 0
			copyData = func(dst io.Writer, r io.Reader) (int64, error) {
				if calls++; calls == tt.during {
					cancel()
				}
				return io.Copy(dst, r)
			}
			t.Cleanup(func() { copyData = io.Copy })
			before := snapshot(t, src)

			result, err := Shots(ctx, picks(src, "a.jpg", "b.jpg"), dest, DefaultOptions(), nil)

			assert.True(t, errors.Is(err, context.Canceled), err)
			assert.Empty(t, result.Failures)
			assert.Len(t, result.Exported, len(tt.want)/2)
			got := destNames(t, dest)
			slices.Sort(got)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, before, snapshot(t, src))
		})
	}
}

// An .xmp file applies to every photo of its name, so shots with the same name must
// not meet where one of them has edits.
func TestShots_EditsNeverReachAnotherShot(t *testing.T) {
	tests := []struct {
		name  string
		there []string // in the destination before
		src   []string
		pick  []string
		want  []string
	}{
		{
			name: "edits first", src: []string{"a/IMG_1.JPG", "a/IMG_1.xmp", "b/IMG_1.CR3"},
			pick: []string{"a/IMG_1.JPG", "b/IMG_1.CR3"},
			want: []string{"IMG_1.JPG", "IMG_1.xmp", "IMG_1_1.CR3"},
		},
		{
			name: "edits second", src: []string{"a/IMG_1.JPG", "a/IMG_1.xmp", "b/IMG_1.CR3"},
			pick: []string{"b/IMG_1.CR3", "a/IMG_1.JPG"},
			want: []string{"IMG_1.CR3", "IMG_1_1.JPG", "IMG_1_1.xmp"},
		},
		{
			name: "edits in the destination, in another case", there: []string{"img_1.XMP"},
			src: []string{"a/IMG_1.CR3"}, pick: []string{"a/IMG_1.CR3"},
			want: []string{"img_1.XMP", "IMG_1_1.CR3"},
		},
		{
			name: "edits coming, photo there", there: []string{"IMG_1.CR3", "IMG_1_1.jpg"},
			src: []string{"a/IMG_1.JPG", "a/IMG_1.xmp"}, pick: []string{"a/IMG_1.JPG"},
			want: []string{"IMG_1.CR3", "IMG_1_1.jpg", "IMG_1_2.JPG", "IMG_1_2.xmp"},
		},
		{
			name: "no edits on either side", there: []string{"IMG_1.CR3"},
			src: []string{"a/IMG_1.JPG"}, pick: []string{"a/IMG_1.JPG"},
			want: []string{"IMG_1.CR3", "IMG_1.JPG"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, dest := t.TempDir(), t.TempDir()
			put(t, src, tt.src...)
			put(t, dest, tt.there...)

			result := export(t, src, picks(src, tt.pick...), dest, DefaultOptions())

			assert.Empty(t, result.Failures)
			assert.ElementsMatch(t, tt.want, destNames(t, dest))
		})
	}
}
