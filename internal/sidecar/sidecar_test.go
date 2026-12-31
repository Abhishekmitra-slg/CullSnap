package sidecar

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/shots/shotstest"
	"cullsnap/internal/xmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// folder writes the files, each holding its name unless it is a rating, and lists
// them.
func folder(t *testing.T, files ...string) (string, *Folder) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		put(t, filepath.Join(dir, name), []byte(name))
	}
	return dir, list(t, dir)
}

func list(t *testing.T, dir string) *Folder {
	t.Helper()
	f, err := List(context.Background(), dir)
	require.NoError(t, err)
	return f
}

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

func rated(t *testing.T, stars int) []byte {
	t.Helper()
	data, err := xmp.New(stars)
	require.NoError(t, err)
	return data
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	found := make([]string, 0, len(entries))
	for _, e := range entries {
		found = append(found, e.Name())
	}
	return found
}

func stars(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	got, found, err := xmp.Rating(data)
	require.NoError(t, err)
	require.True(t, found)
	return got
}

func TestWhichFile(t *testing.T) {
	for name, c := range map[string]struct {
		files       []string
		photo, want string
	}{
		"new for a RAW":                     {[]string{"IMG_1.CR3"}, "IMG_1.CR3", "IMG_1.xmp"},
		"new for a JPEG":                    {[]string{"IMG_1.JPG"}, "IMG_1.JPG", "IMG_1.JPG.xmp"},
		"new for a video":                   {[]string{"IMG_1.MOV"}, "IMG_1.MOV", "IMG_1.MOV.xmp"},
		"RAW takes the short name":          {[]string{"IMG_1.CR3", "IMG_1.JPG", "IMG_1.xmp", "IMG_1.CR3.xmp"}, "IMG_1.CR3", "IMG_1.xmp"},
		"RAW takes the full name":           {[]string{"IMG_1.CR3", "IMG_1.CR3.xmp"}, "IMG_1.CR3", "IMG_1.CR3.xmp"},
		"JPEG beside a RAW":                 {[]string{"IMG_1.CR3", "IMG_1.JPG", "IMG_1.xmp"}, "IMG_1.JPG", "IMG_1.JPG.xmp"},
		"two RAWs, new":                     {[]string{"IMG_1.CR3", "IMG_1.DNG"}, "IMG_1.DNG", "IMG_1.DNG.xmp"},
		"two RAWs, short name has no owner": {[]string{"IMG_1.CR3", "IMG_1.DNG", "IMG_1.xmp"}, "IMG_1.CR3", "IMG_1.CR3.xmp"},
		"two RAWs and a JPEG":               {[]string{"IMG_1.CR3", "IMG_1.DNG", "IMG_1.JPG", "IMG_1.xmp"}, "IMG_1.CR3", "IMG_1.CR3.xmp"},
		"JPEG owns the short name":          {[]string{"IMG_1.JPG", "IMG_1.xmp"}, "IMG_1.JPG", "IMG_1.xmp"},
		"JPEG prefers the full name":        {[]string{"IMG_1.JPG", "IMG_1.xmp", "IMG_1.JPG.xmp"}, "IMG_1.JPG", "IMG_1.JPG.xmp"},
		"JPEG and HEIC, no owner":           {[]string{"IMG_1.JPG", "IMG_1.HEIC", "IMG_1.xmp"}, "IMG_1.JPG", "IMG_1.JPG.xmp"},
		"unknown file, no owner":            {[]string{"IMG_1.JPG", "IMG_1.dat", "IMG_1.xmp"}, "IMG_1.JPG", "IMG_1.JPG.xmp"},
		"video alone owns the short name":   {[]string{"IMG_1.MOV", "IMG_1.xmp"}, "IMG_1.MOV", "IMG_1.xmp"},
		"video beside a photo":              {[]string{"IMG_1.MOV", "IMG_1.JPG", "IMG_1.xmp"}, "IMG_1.MOV", "IMG_1.MOV.xmp"},
		"upper case":                        {[]string{"IMG_1.CR3", "IMG_1.XMP"}, "IMG_1.CR3", "IMG_1.XMP"},
		"other case in the name":            {[]string{"IMG_1.JPG", "img_1.jpg.XMP"}, "IMG_1.JPG", "img_1.jpg.XMP"},
		"hidden sidecars are not sidecars":  {[]string{"IMG_1.CR3", "._IMG_1.xmp"}, "IMG_1.CR3", "IMG_1.xmp"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, f := folder(t, c.files...)
			got, err := f.Read(filepath.Join(dir, c.photo))
			require.NoError(t, err)
			assert.Equal(t, filepath.Join(dir, c.want), got.Path)
			assert.Equal(t, slices.Contains(c.files, c.want), got.Exists)
		})
	}
}

func TestLivePhotoOwnsTheShortName(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "IMG_1.JPG"), shotstest.LiveJPEG(t, shotstest.LiveID))
	put(t, filepath.Join(dir, "IMG_1.MOV"), shotstest.LiveMOV(shotstest.LiveID, nil))
	put(t, filepath.Join(dir, "IMG_1.xmp"), rated(t, 2))

	got, err := list(t, dir).Read(filepath.Join(dir, "IMG_1.JPG"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "IMG_1.xmp"), got.Path)
}

func TestTwoSpellingsAreNotGuessed(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"IMG_1.CR3", "img_1.XMP", "Img_1.xmp"} {
		put(t, filepath.Join(dir, name), []byte(name))
	}
	if len(names(t, dir)) != 3 {
		t.Skip("this disk does not tell case apart")
	}
	_, err := list(t, dir).Read(filepath.Join(dir, "IMG_1.CR3"))
	assert.ErrorIs(t, err, ErrRefused)
}

func TestWriteCreatesAndChanges(t *testing.T) {
	dir, f := folder(t, "IMG_1.CR3")
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")

	got, err := f.Write(context.Background(), photo, 0, 3)
	require.NoError(t, err)
	assert.True(t, got.Exists)
	assert.Equal(t, side, got.Path)
	assert.Equal(t, int64(len(got.Data)), got.Size)
	assert.False(t, got.ModTime.IsZero())
	assert.Equal(t, 3, stars(t, side))

	before := got.Data
	got, err = f.Write(context.Background(), photo, 3, 5)
	require.NoError(t, err)
	want, err := xmp.WithRating(before, 5)
	require.NoError(t, err)
	assert.Equal(t, want, got.Data)

	assert.Equal(t, []string{"IMG_1.CR3", "IMG_1.xmp"}, names(t, dir))
	data, err := os.ReadFile(photo)
	require.NoError(t, err)
	assert.Equal(t, "IMG_1.CR3", string(data), "the photo stays as it is")
}

func TestWriteLeavesAlone(t *testing.T) {
	t.Run("no file to say 0", func(t *testing.T) {
		dir, f := folder(t, "IMG_1.CR3")
		got, err := f.Write(context.Background(), filepath.Join(dir, "IMG_1.CR3"), 0, 0)
		require.NoError(t, err)
		assert.False(t, got.Exists)
		assert.Equal(t, []string{"IMG_1.CR3"}, names(t, dir))
	})
	for name, content := range map[string]struct {
		data  []byte
		stars int
	}{
		"same stars":     {rated(t, 4), 4},
		"rejected is 0":  {rated(t, -1), 0},
		"no rating is 0": {[]byte(`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description/></rdf:RDF>`), 0},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
			put(t, photo, nil)
			put(t, side, content.data)

			_, err := list(t, dir).Write(context.Background(), photo, content.stars, content.stars)
			require.NoError(t, err)
			data, err := os.ReadFile(side)
			require.NoError(t, err)
			assert.Equal(t, content.data, data)
		})
	}
}

// refused checks that a write fails with want and changes no file.
func refused(t *testing.T, dir string, f *Folder, base int, want error) {
	t.Helper()
	before := contents(t, dir)
	_, err := f.Write(context.Background(), filepath.Join(dir, "IMG_1.CR3"), base, 5)
	require.ErrorIs(t, err, want)
	assert.Equal(t, before, contents(t, dir))
}

func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, name := range names(t, dir) {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			data = []byte("not a readable file")
		}
		found[name] = string(data)
	}
	return found
}

func TestWriteRefuses(t *testing.T) {
	setup := func(t *testing.T, side []byte) (string, *Folder) {
		t.Helper()
		dir := t.TempDir()
		put(t, filepath.Join(dir, "IMG_1.CR3"), nil)
		if side != nil {
			put(t, filepath.Join(dir, "IMG_1.xmp"), side)
		}
		return dir, list(t, dir)
	}

	t.Run("changed since it was seen", func(t *testing.T) {
		dir, f := setup(t, rated(t, 2))
		refused(t, dir, f, 1, ErrChanged)
	})
	t.Run("gone since it was seen", func(t *testing.T) {
		dir, f := setup(t, rated(t, 2))
		require.NoError(t, os.Remove(filepath.Join(dir, "IMG_1.xmp")))
		refused(t, dir, f, 2, ErrChanged)
	})
	t.Run("not understood", func(t *testing.T) {
		dir, f := setup(t, []byte("not xml"))
		refused(t, dir, f, 0, xmp.ErrUnsupported)
	})
	t.Run("photo gone", func(t *testing.T) {
		dir, f := setup(t, nil)
		require.NoError(t, os.Remove(filepath.Join(dir, "IMG_1.CR3")))
		refused(t, dir, f, 0, ErrNoPhoto)
	})
	t.Run("folder with the name", func(t *testing.T) {
		dir, _ := setup(t, nil)
		require.NoError(t, os.Mkdir(filepath.Join(dir, "IMG_1.xmp"), 0o755))
		refused(t, dir, list(t, dir), 0, ErrRefused)
	})
	t.Run("link", func(t *testing.T) {
		dir, _ := setup(t, nil)
		target := filepath.Join(t.TempDir(), "elsewhere.xmp")
		put(t, target, rated(t, 2))
		if err := os.Symlink(target, filepath.Join(dir, "IMG_1.xmp")); err != nil {
			t.Skip("links cannot be made here:", err)
		}
		refused(t, dir, list(t, dir), 2, ErrRefused)
		assert.Equal(t, 2, stars(t, target))
	})
	t.Run("read-only file", func(t *testing.T) {
		dir, f := setup(t, rated(t, 2))
		side := filepath.Join(dir, "IMG_1.xmp")
		require.NoError(t, os.Chmod(side, 0o444))
		t.Cleanup(func() { _ = os.Chmod(side, 0o644) })
		refused(t, dir, f, 2, ErrRefused)
	})
}

func TestReadOnlyFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions do not stop writing here")
	}
	for name, side := range map[string][]byte{"new": nil, "existing": rated(t, 2)} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, filepath.Join(dir, "IMG_1.CR3"), nil)
			base := 0
			if side != nil {
				put(t, filepath.Join(dir, "IMG_1.xmp"), side)
				base = 2
			}
			f := list(t, dir)
			require.NoError(t, os.Chmod(dir, 0o555))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			refused(t, dir, f, base, os.ErrPermission)
		})
	}
}

func TestFileThatAppearsBeforeTheRename(t *testing.T) {
	dir := t.TempDir()
	side := filepath.Join(dir, "IMG_1.xmp")
	theirs := rated(t, 1)
	put(t, side, theirs)

	// What was read says that there was no file.
	_, err := replace(&File{Path: side}, rated(t, 5), func() error { return nil })

	require.ErrorIs(t, err, ErrChanged)
	assert.Equal(t, map[string]string{"IMG_1.xmp": string(theirs)}, contents(t, dir))
}

func TestFileThatChangesBeforeTheRename(t *testing.T) {
	dir := t.TempDir()
	side := filepath.Join(dir, "IMG_1.xmp")
	theirs := rated(t, 1)
	put(t, side, theirs)

	// What was read is not what is there.
	_, err := replace(&File{Path: side, Exists: true, Data: rated(t, 2)}, rated(t, 5), func() error { return nil })

	require.ErrorIs(t, err, ErrChanged)
	assert.Equal(t, map[string]string{"IMG_1.xmp": string(theirs)}, contents(t, dir))
}

func TestLeftoverReservation(t *testing.T) {
	dir := t.TempDir()
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
	put(t, photo, nil)
	require.NoError(t, filemove.Reserve(side, "IMG_1.xmp"))
	f := list(t, dir)

	got, err := f.Read(photo)
	require.NoError(t, err)
	assert.False(t, got.Exists)

	_, err = f.Write(context.Background(), photo, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, 4, stars(t, side))
	assert.Equal(t, []string{"IMG_1.CR3", "IMG_1.xmp"}, names(t, dir))
}

func TestReservationIsKnownInARenamedFolder(t *testing.T) {
	before := filepath.Join(t.TempDir(), "shoot")
	require.NoError(t, os.Mkdir(before, 0o755))
	put(t, filepath.Join(before, "IMG_1.CR3"), nil)
	// The reservation is left by a crash before the rename.
	side := filepath.Join(before, "IMG_1.xmp")
	require.NoError(t, filemove.Reserve(side, reservedFor(side)))
	after := before + " 2027"
	require.NoError(t, os.Rename(before, after))

	_, err := list(t, after).Write(context.Background(), filepath.Join(after, "IMG_1.CR3"), 0, 4)

	require.NoError(t, err)
	assert.Equal(t, 4, stars(t, filepath.Join(after, "IMG_1.xmp")))
}

func TestWriteReturnsWhatIsOnDisk(t *testing.T) {
	dir, f := folder(t, "IMG_1.CR3")
	got, err := f.Write(context.Background(), filepath.Join(dir, "IMG_1.CR3"), 0, 3)
	require.NoError(t, err)

	now, err := f.Read(filepath.Join(dir, "IMG_1.CR3"))
	require.NoError(t, err)
	assert.Equal(t, now.Data, got.Data)
	assert.Equal(t, now.Size, got.Size)
	assert.True(t, now.ModTime.Equal(got.ModTime))
}

func TestPermissionsStay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such permissions")
	}
	dir := t.TempDir()
	photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
	put(t, photo, nil)
	put(t, side, rated(t, 2))
	require.NoError(t, os.Chmod(side, 0o640))

	_, err := list(t, dir).Write(context.Background(), photo, 2, 3)
	require.NoError(t, err)
	info, err := os.Stat(side)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

func TestPhotoElsewhere(t *testing.T) {
	_, f := folder(t, "IMG_1.CR3")
	_, err := f.Read(filepath.Join(t.TempDir(), "IMG_1.CR3"))
	assert.Error(t, err)
}

// age makes a file look as old as d.
func age(t *testing.T, path string, d time.Duration) {
	t.Helper()
	then := time.Now().Add(-d)
	require.NoError(t, os.Chtimes(path, then, then))
}

func TestUnfinishedReservation(t *testing.T) {
	for name, content := range map[string]string{
		"empty": "",
		"cut":   "CullSnap reserved th",
		"zeros": "\x00\x00\x00\x00",
		// A power cut can leave the whole length and none of the text.
		"all zeros": strings.Repeat("\x00", len("CullSnap reserved this name for IMG_1.xmp\n")),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
			put(t, photo, nil)
			put(t, side, []byte(content))

			// It can still be another program's file that is about to be filled.
			_, err := list(t, dir).Write(context.Background(), photo, 0, 4)
			require.ErrorIs(t, err, xmp.ErrUnsupported)

			age(t, side, 2*unfinishedAge)
			_, err = list(t, dir).Write(context.Background(), photo, 0, 4)
			require.NoError(t, err)
			assert.Equal(t, 4, stars(t, side))
		})
	}
}

func TestListSweepsOldReservations(t *testing.T) {
	dir := t.TempDir()
	whole, cut := filepath.Join(dir, "A.xmp"), filepath.Join(dir, "B.xmp")
	require.NoError(t, filemove.Reserve(whole, "A.xmp"))
	put(t, cut, []byte("CullSnap reserved"))
	put(t, filepath.Join(dir, "C.xmp"), nil)
	put(t, filepath.Join(dir, "D.xmp"), []byte("someone's notes"))

	list(t, dir)
	assert.Equal(t, []string{"A.xmp", "B.xmp", "C.xmp", "D.xmp"}, names(t, dir), "new ones stay")

	for _, name := range names(t, dir) {
		age(t, filepath.Join(dir, name), 2*sweepAge)
	}
	list(t, dir)
	assert.Equal(t, []string{"C.xmp", "D.xmp"}, names(t, dir))
}

func TestEmptyFileThatMayNotBeReplaced(t *testing.T) {
	for name, lock := range map[string]func(t *testing.T, side string){
		"read-only": func(t *testing.T, side string) {
			t.Helper()
			require.NoError(t, os.Chmod(side, 0o444))
		},
		"second name": func(t *testing.T, side string) {
			t.Helper()
			if runtime.GOOS == "windows" {
				t.Skip("hard links are not detected on Windows")
			}
			if err := os.Link(side, filepath.Join(t.TempDir(), "other.xmp")); err != nil {
				t.Skip("hard links cannot be made here:", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			photo, side := filepath.Join(dir, "IMG_1.CR3"), filepath.Join(dir, "IMG_1.xmp")
			put(t, photo, nil)
			put(t, side, nil)
			age(t, side, 2*unfinishedAge)
			lock(t, side)
			t.Cleanup(func() { _ = os.Chmod(side, 0o644) })

			refused(t, dir, list(t, dir), 0, ErrRefused)
		})
	}
}
