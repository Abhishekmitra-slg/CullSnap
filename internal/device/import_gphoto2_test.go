//go:build linux || darwin

package device

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newGphoto2Import(t *testing.T, binary string) *gphoto2Import {
	t.Helper()
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	dest := filepath.Join(base, "camera")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	return &gphoto2Import{
		binary:       binary,
		destDir:      dest,
		stagingDir:   filepath.Join(base, gphoto2StagingName),
		stallTimeout: time.Minute,
	}
}

func wantGphoto2Import(t *testing.T, g *gphoto2Import, wantCount int, want map[string]string) {
	t.Helper()
	g.imported, g.photosOnDevice = 0, 0
	if count, err := g.importAll(context.Background()); err != nil || count != wantCount {
		t.Fatalf("importAll = %d, %v; want %d, nil", count, err, wantCount)
	}
	wantImported(t, g.destDir, want)
	if _, err := os.Stat(g.stagingDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staging folder still exists: %v", err)
	}
}

// realGphoto2 imports from a folder, which gphoto2 can treat as a camera.
func realGphoto2(t *testing.T, camera string) *gphoto2Import {
	t.Helper()
	binary, err := resolveSecureBinary("gphoto2")
	if err != nil {
		if os.Getenv("CULLSNAP_TEST_GPHOTO2") != "" {
			t.Fatal(err)
		}
		t.Skip("gphoto2 is not installed")
	}
	g := newGphoto2Import(t, binary)
	g.cameraArgs = []string{"--port", "disk:" + camera, "--camera", "Mass Storage Camera"}
	return g
}

func writePhoto(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, photoTime, photoTime); err != nil {
		t.Fatal(err)
	}
}

func TestRealGphoto2_KeepsEveryPhotoAndRepeats(t *testing.T) {
	camera := t.TempDir()
	dcim := filepath.Join(camera, "store_00010001", "DCIM")
	writePhoto(t, filepath.Join(dcim, "100CANON", "IMG_0001.JPG"), "photo A")
	writePhoto(t, filepath.Join(dcim, "101 CANON", "IMG_0001.JPG"), "photo B")
	writePhoto(t, filepath.Join(dcim, "top.jpg"), "photo C")
	writePhoto(t, filepath.Join(camera, "store_00010001", "Music", "a.jpg"), "not a photo folder")
	writePhoto(t, filepath.Join(camera, "store_00020001", "DCIM", "100CANON", "IMG_0001.JPG"), "photo D")

	g := realGphoto2(t, camera)
	want := map[string]string{
		"100CANON/IMG_0001.JPG":     "photo A",
		"100CANON/IMG_0001 (2).JPG": "photo D",
		"101 CANON/IMG_0001.JPG":    "photo B",
		"top.jpg":                   "photo C",
	}
	wantGphoto2Import(t, g, 4, want)
	wantGphoto2Import(t, g, 4, want)

	// The card was cleared and the camera started counting again. Name, size and
	// time are the same, so only the content tells the photos apart.
	writePhoto(t, filepath.Join(dcim, "top.jpg"), "photo E")
	want["top (2).jpg"] = "photo E"
	wantGphoto2Import(t, g, 4, want)
}

func TestRealGphoto2_SeveralBatches(t *testing.T) {
	camera := t.TempDir()
	want := map[string]string{}
	for i := range 2*gphoto2BatchSize + 5 {
		name := fmt.Sprintf("IMG_%04d.JPG", i)
		content := fmt.Sprintf("photo %d", i)
		writePhoto(t, filepath.Join(camera, "DCIM", "100CANON", name), content)
		want["100CANON/"+name] = content
	}
	wantGphoto2Import(t, realGphoto2(t, camera), len(want), want)
}

func TestRealGphoto2_NoDCIM(t *testing.T) {
	camera := t.TempDir()
	writePhoto(t, filepath.Join(camera, "store_00010001", "Music", "a.jpg"), "x")
	if _, err := realGphoto2(t, camera).importAll(context.Background()); !errors.Is(err, errNoDCIM) {
		t.Fatalf("err = %v, want errNoDCIM", err)
	}
}

// fakeGphoto2 stands in for gphoto2 with faults a simulated camera cannot have.
// names are the photos in /DCIM; get is shell code that downloads photo number $n
// to the file $out.
func fakeGphoto2(t *testing.T, names []string, get string) *gphoto2Import {
	t.Helper()
	list := ""
	for _, name := range names {
		list += "/DCIM/" + name + "\n"
	}
	script := `#!/bin/sh
case "$*" in
*"--folder / --list-folders") echo /DCIM; exit ;;
*--list-folders) exit ;;
esac
cat <<'LIST'
` + list + `LIST
case "$*" in *--get-file*) ;; *) exit ;; esac
for range; do :; done
n=${range%-*}; out=1
while [ "$n" -le "${range#*-}" ]; do
` + get + `
n=$((n+1)); out=$((out+1))
done
`
	binary := filepath.Join(t.TempDir(), "gphoto2")
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil { //nolint:gosec // G306: must be executable
		t.Fatal(err)
	}
	return newGphoto2Import(t, binary)
}

func TestGphoto2_BadPhotoDoesNotStopOrMisnameOthers(t *testing.T) {
	for name, get := range map[string]string{
		"read error": `[ "$n" = 3 ] && { echo "*** Error (-7: 'I/O problem') ***" >&2; exit 1; }; echo "$n" > "$out"`,
		// gphoto2 skips these silently and does not leave a gap in the numbers.
		"unsupported": `if [ "$n" = 3 ]; then out=$((out-1)); else echo "$n" > "$out"; fi`,
	} {
		t.Run(name, func(t *testing.T) {
			g := fakeGphoto2(t, []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg"}, get)
			count, err := g.importAll(context.Background())
			if count != 4 || err == nil || !strings.Contains(err.Error(), "1 files or folders") {
				t.Errorf("importAll = %d, %v; want 4 and one failure", count, err)
			}
			wantImported(t, g.destDir, map[string]string{"a.jpg": "1\n", "b.jpg": "2\n", "d.jpg": "4\n", "e.jpg": "5\n"})
		})
	}
}

func TestGphoto2_RejectsUnsafeNames(t *testing.T) {
	g := fakeGphoto2(t, []string{"../../evil.jpg", "..", "ok.jpg"}, `echo "$n" > "$out"`)
	if count, err := g.importAll(context.Background()); count != 1 || err == nil {
		t.Errorf("importAll = %d, %v; want 1 and an error", count, err)
	}
	wantImported(t, filepath.Dir(g.destDir), map[string]string{"camera/ok.jpg": "3\n"})
}

func TestGphoto2_StopsWhenEverythingFails(t *testing.T) {
	names := strings.Split(strings.Repeat("x.jpg ", 50), " ")[:50]
	g := fakeGphoto2(t, names, `exit 1`)
	if count, err := g.importAll(context.Background()); count != 0 || err == nil || g.failed != maxFailuresInARow {
		t.Errorf("importAll = %d, %v after %d failures; want 0 and an error after %d", count, err, g.failed, maxFailuresInARow)
	}
}

func TestGphoto2_StopsWhenStalled(t *testing.T) {
	g := fakeGphoto2(t, []string{"a.jpg", "b.jpg"}, `exec sleep 60`)
	g.stallTimeout = 500 * time.Millisecond
	start := time.Now()
	if _, err := g.importAll(context.Background()); !errors.Is(err, errGphoto2Stalled) {
		t.Errorf("err = %v, want errGphoto2Stalled", err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Errorf("took %v", elapsed)
	}
}

func TestGphoto2_Cancelled(t *testing.T) {
	g := fakeGphoto2(t, []string{"a.jpg"}, `echo "$n" > "$out"`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.importAll(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestGphoto2Port(t *testing.T) {
	const header = "Model                          Port            \n----------------------------------------------------------\n"
	tests := []struct {
		name, output, want string
		wantErr            bool
	}{
		{"none", header, "", true},
		{"one", header + "Canon EOS R5                   usb:001,005     \n", "usb:001,005", false},
		{"memory card is not a camera", header + "Mass Storage Camera            disk:/media/a  \nNikon Z6                       usb:020,007\n", "usb:020,007", false},
		{"two", header + "Canon EOS R5                   usb:001,005     \nNikon Z6                       usb:001,006     \n", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := gphoto2Port([]byte(tt.output))
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("gphoto2Port = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// A cancel while gphoto2 is downloading kills it. Nothing of the unfinished batch
// reaches the import folder, and the staging folder is removed.
func TestGphoto2_CancelDuringDownload(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	g := fakeGphoto2(t, []string{"a.jpg", "b.jpg"},
		`if [ "$n" = 2 ]; then : > '`+started+`'; exec sleep 60; fi; echo "$n" > "$out"`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	begin := time.Now()
	count, err := g.importAll(ctx)
	if count != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("importAll = %d, %v; want 0, context.Canceled", count, err)
	}
	if elapsed := time.Since(begin); elapsed > 30*time.Second {
		t.Errorf("took %v", elapsed)
	}
	wantImported(t, g.destDir, map[string]string{})
	if _, err := os.Stat(g.stagingDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staging folder still exists: %v", err)
	}
}

func TestGphoto2_CancelBetweenPhotosAndContinue(t *testing.T) {
	g := fakeGphoto2(t, []string{"a.jpg", "b.jpg", "c.jpg"}, `echo "$n" > "$out"`)
	ctx := cancelWhen(func() bool {
		_, err := os.Stat(filepath.Join(g.destDir, "a.jpg"))
		return err == nil
	})
	// exec.CommandContext needs Done, which this context does not have, so only
	// the steps between the downloads see the cancel.
	count, err := g.importAll(ctx)
	if count != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("importAll = %d, %v; want 1, context.Canceled", count, err)
	}
	wantImported(t, g.destDir, map[string]string{"a.jpg": "1\n"})
	wantGphoto2Import(t, g, 3, map[string]string{"a.jpg": "1\n", "b.jpg": "2\n", "c.jpg": "3\n"})
}
