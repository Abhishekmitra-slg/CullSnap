package device

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// photoTime is the default modification time of files made by newCard.
var photoTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

type cardFile struct {
	content  string
	modified time.Time // zero means photoTime
}

func newCard(t *testing.T, files map[string]cardFile) string {
	t.Helper()
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for name, file := range files {
		path := filepath.Join(root, "DCIM", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if file.modified.IsZero() {
			file.modified = photoTime
		}
		if err := os.Chtimes(path, file.modified, file.modified); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func wantImported(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		got[filepath.ToSlash(rel)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("imported files = %q\nwant %q", got, want)
	}
}

func TestImportDCIM_CopiesAndRepeats(t *testing.T) {
	card := newCard(t, map[string]cardFile{
		"100CANON/IMG_0001.JPG": {content: "one"},
		"100CANON/IMG_0002.JPG": {content: "two"},
		"Camera/Burst/3.jpg":    {content: "nested"},
		"loose.jpg":             {content: "directly in DCIM"},
	})
	want := map[string]string{
		"100CANON/IMG_0001.JPG": "one", "100CANON/IMG_0002.JPG": "two",
		"Camera/Burst/3.jpg": "nested", "loose.jpg": "directly in DCIM",
	}
	dest := t.TempDir()
	for range 2 {
		count, err := importDCIM(context.Background(), card, dest)
		if err != nil || count != len(want) {
			t.Fatalf("importDCIM = %d, %v; want %d", count, err, len(want))
		}
		wantImported(t, dest, want)
	}
	info, err := os.Stat(filepath.Join(dest, "loose.jpg"))
	if err != nil || !info.ModTime().Equal(photoTime) {
		t.Errorf("time of imported photo = %v, %v; want %v", info.ModTime(), err, photoTime)
	}
}

func TestImportDCIM_NeverOverwrites(t *testing.T) {
	const name = "100CANON/IMG_0001.JPG"
	later := photoTime.Add(24 * time.Hour)
	noTime := time.Unix(0, 0)
	tests := []struct {
		name          string
		first, second cardFile
		want          map[string]string
	}{
		{
			"different size",
			cardFile{content: "photo A"},
			cardFile{content: "longer photo B", modified: later},
			map[string]string{name: "photo A", "100CANON/IMG_0001 (2).JPG": "longer photo B"},
		},
		{
			"same size",
			cardFile{content: "photo A"},
			cardFile{content: "photo B", modified: later},
			map[string]string{name: "photo A", "100CANON/IMG_0001 (2).JPG": "photo B"},
		},
		{
			"same size, times unknown",
			cardFile{content: "photo A", modified: noTime},
			cardFile{content: "photo B", modified: noTime},
			map[string]string{name: "photo A", "100CANON/IMG_0001 (2).JPG": "photo B"},
		},
		{
			"same photo with another time",
			cardFile{content: "photo A"},
			cardFile{content: "photo A", modified: later},
			map[string]string{name: "photo A"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dest := t.TempDir()
			// The last import repeats the second card and must not add a copy.
			for _, file := range []cardFile{tt.first, tt.second, tt.second} {
				if _, err := importDCIM(context.Background(), newCard(t, map[string]cardFile{name: file}), dest); err != nil {
					t.Fatal(err)
				}
			}
			wantImported(t, dest, tt.want)
		})
	}
}

func TestImportDCIM_NothingToImportIsAnError(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	linked := t.TempDir()
	if runtime.GOOS != "windows" { // creating links needs extra rights there
		if err := os.Symlink(t.TempDir(), filepath.Join(linked, "DCIM")); err != nil {
			t.Fatal(err)
		}
	}
	for name, root := range map[string]string{
		"card removed":   filepath.Join(t.TempDir(), "gone"),
		"no DCIM":        t.TempDir(),
		"DCIM is a link": linked,
	} {
		t.Run(name, func(t *testing.T) {
			if count, err := importDCIM(context.Background(), root, t.TempDir()); err == nil || count != 0 {
				t.Errorf("importDCIM = %d, %v; want 0 and an error", count, err)
			}
		})
	}
}

func TestImportDCIM_EmptyDCIM(t *testing.T) {
	root := newCard(t, nil)
	if err := os.Mkdir(filepath.Join(root, "DCIM"), 0o700); err != nil {
		t.Fatal(err)
	}
	if count, err := importDCIM(context.Background(), root, t.TempDir()); err != nil || count != 0 {
		t.Errorf("importDCIM = %d, %v; want 0, nil", count, err)
	}
}

func TestImportDCIM_PhoneStorages(t *testing.T) {
	phone := t.TempDir()
	for storage, content := range map[string]string{"Internal storage": "internal", "SD card": "card"} {
		card := newCard(t, map[string]cardFile{"Camera/1.jpg": {content: content}})
		if err := os.CopyFS(filepath.Join(phone, storage), os.DirFS(card)); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	if count, err := importDCIM(context.Background(), phone, dest); err != nil || count != 2 {
		t.Fatalf("importDCIM = %d, %v; want 2, nil", count, err)
	}
	wantImported(t, dest, map[string]string{"Camera/1.jpg": "internal", "Camera/1 (2).jpg": "card"})
}

func TestImportDCIM_ReportsUnreadableStorage(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that this user cannot read")
	}
	phone := t.TempDir()
	card := newCard(t, map[string]cardFile{"A/1.jpg": {content: "x"}})
	if err := os.CopyFS(filepath.Join(phone, "Internal storage"), os.DirFS(card)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(phone, "SD card"), 0o000); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if count, err := importDCIM(context.Background(), phone, dest); err == nil || count != 1 {
		t.Errorf("importDCIM = %d, %v; want 1 and an error", count, err)
	}
	wantImported(t, dest, map[string]string{"A/1.jpg": "x"})
}

func TestImportDCIM_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dest := t.TempDir()
	card := newCard(t, map[string]cardFile{"A/1.jpg": {content: "x"}})
	if _, err := importDCIM(ctx, card, dest); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	wantImported(t, dest, map[string]string{})
}

func TestImportDCIM_ReportsFailures(t *testing.T) {
	card := newCard(t, map[string]cardFile{"A/1.jpg": {content: "x"}, "B/2.jpg": {content: "y"}})
	dest := t.TempDir()
	// A file where folder A belongs makes that photo fail on every platform.
	if err := os.WriteFile(filepath.Join(dest, "A"), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	count, err := importDCIM(context.Background(), card, dest)
	if err == nil || count != 1 {
		t.Errorf("importDCIM = %d, %v; want 1 and an error", count, err)
	}
	wantImported(t, dest, map[string]string{"A": "in the way", "B/2.jpg": "y"})
}

func TestImportDCIM_StopsWhenEverythingFails(t *testing.T) {
	files := map[string]cardFile{}
	for _, name := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		files["A/"+name+".jpg"] = cardFile{content: "x"}
	}
	files["B/8.jpg"] = cardFile{content: "never reached"}
	dest := t.TempDir()
	if err := os.WriteFile(filepath.Join(dest, "A"), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := importDCIM(context.Background(), newCard(t, files), dest); err == nil {
		t.Error("want an error")
	}
	wantImported(t, dest, map[string]string{"A": "in the way"})
}

func TestImportDCIM_DoesNotFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating links needs extra rights on Windows")
	}
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	card := newCard(t, map[string]cardFile{"A/1.jpg": {content: "x"}})
	if err := os.Symlink(secret, filepath.Join(card, "DCIM", "A", "2.jpg")); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := importDCIM(context.Background(), card, dest); err != nil {
		t.Fatal(err)
	}
	wantImported(t, dest, map[string]string{"A/1.jpg": "x"})
}

// Photos that differ only in content must both be kept, also when the second one
// appears after an earlier import.
func TestImportDCIM_SameNameSizeAndTimeOnTwoStorages(t *testing.T) {
	modified := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	phone := t.TempDir()
	addStorage := func(storage, content string) {
		dir := filepath.Join(phone, storage, "DCIM", "Camera")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "1.jpg")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	importPhone := func(wantCount int, want map[string]string) {
		t.Helper()
		if count, err := importDCIM(context.Background(), phone, dest); err != nil || count != wantCount {
			t.Fatalf("importDCIM = %d, %v; want %d, nil", count, err, wantCount)
		}
		wantImported(t, dest, want)
	}

	addStorage("Internal storage", "photo A")
	importPhone(1, map[string]string{"Camera/1.jpg": "photo A"})

	addStorage("SD card", "photo B")
	both := map[string]string{"Camera/1.jpg": "photo A", "Camera/1 (2).jpg": "photo B"}
	importPhone(2, both)
	importPhone(2, both)
}

func TestImportDCIM_SkipsHiddenEntries(t *testing.T) {
	card := newCard(t, map[string]cardFile{
		"100CANON/IMG_0001.JPG":   {content: "one"},
		"100CANON/._IMG_0001.JPG": {content: "macOS companion"},
		".Trashes/501/gone.jpg":   {content: "deleted"},
	})
	dest := t.TempDir()

	imported, err := importDCIM(context.Background(), card, dest)
	if err != nil {
		t.Fatal(err)
	}
	if imported != 1 {
		t.Errorf("imported = %d, want 1", imported)
	}
	wantImported(t, dest, map[string]string{"100CANON/IMG_0001.JPG": "one"})
}

func TestCountFilesRecursive_SkipsHiddenEntries(t *testing.T) {
	card := newCard(t, map[string]cardFile{
		"a.jpg":             {content: "one"},
		"._a.jpg":           {content: "companion"},
		".thumbnails/t.jpg": {content: "thumbnail"},
	})
	if got := countFilesRecursive(filepath.Join(card, "DCIM")); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
}

func TestImportDCIM_CancelAndContinue(t *testing.T) {
	big := strings.Repeat("x", 3*copyChunk+1)
	files := map[string]cardFile{"a.jpg": {content: "one"}, "b.mov": {content: big}, "c.jpg": {content: "three"}}
	all := map[string]string{"a.jpg": "one", "b.mov": big, "c.jpg": "three"}
	// midCopy holds from the second look at the context during the copy of b.mov,
	// when the first chunk is written.
	midCopy := func() func(dest string) bool {
		looks := 0
		return func(dest string) bool {
			if parts, _ := filepath.Glob(filepath.Join(dest, "b.mov.*.part")); len(parts) == 1 {
				looks++
			}
			return looks > 1
		}
	}
	exists := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	tests := []struct {
		name      string
		files     []string // of the card
		condition func(dest string) bool
		want      []string
	}{
		{
			"inside a large file",
			[]string{"a.jpg", "b.mov", "c.jpg"},
			midCopy(),
			[]string{"a.jpg"},
		},
		{
			// No later file notices the cancel.
			"inside the last file",
			[]string{"a.jpg", "b.mov"},
			midCopy(),
			[]string{"a.jpg"},
		},
		{
			"between files",
			[]string{"a.jpg", "b.mov", "c.jpg"},
			func(dest string) bool { return exists(filepath.Join(dest, "a.jpg")) },
			[]string{"a.jpg"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := map[string]cardFile{}
			for _, name := range tt.files {
				card[name] = files[name]
			}
			root, dest := newCard(t, card), t.TempDir()

			count, err := importDCIM(cancelWhen(func() bool { return tt.condition(dest) }), root, dest)
			if count != len(tt.want) || !errors.Is(err, context.Canceled) {
				t.Errorf("importDCIM = %d, %v; want %d, context.Canceled", count, err, len(tt.want))
			}
			want := map[string]string{}
			for _, name := range tt.want {
				want[name] = all[name]
			}
			wantImported(t, dest, want)

			// The next import skips what is there and adds the rest.
			before, err := os.Stat(filepath.Join(dest, "a.jpg"))
			if err != nil {
				t.Fatal(err)
			}
			count, err = importDCIM(context.Background(), root, dest)
			if count != len(tt.files) || err != nil {
				t.Errorf("second importDCIM = %d, %v; want %d, nil", count, err, len(tt.files))
			}
			for _, name := range tt.files {
				want[name] = all[name]
			}
			wantImported(t, dest, want)
			if after, err := os.Stat(filepath.Join(dest, "a.jpg")); err != nil || !os.SameFile(before, after) {
				t.Errorf("a.jpg was copied again: %v", err)
			}
		})
	}
}

func TestRemovePartFiles(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	const part = "cullsnap-0123abcd.part"
	for _, name := range []string{part, "100APPLE/" + part, "100APPLE/1.jpg", "other.part"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removePartFiles(dir, part)
	wantImported(t, dir, map[string]string{"100APPLE/1.jpg": "x", "other.part": "x"})
}

// cancelWhen returns a context that is cancelled at the first moment the code
// under test looks at it and condition holds, so a test can stop an import at an
// exact point. It is only for code that polls ctx.Err.
func cancelWhen(condition func() bool) context.Context {
	return &conditionContext{Context: context.Background(), condition: condition}
}

type conditionContext struct {
	context.Context
	condition func() bool
	cancelled bool
}

func (c *conditionContext) Err() error {
	c.cancelled = c.cancelled || c.condition()
	if c.cancelled {
		return context.Canceled
	}
	return nil
}
