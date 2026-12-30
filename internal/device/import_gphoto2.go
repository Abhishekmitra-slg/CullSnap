//go:build linux || darwin

package device

import (
	"bytes"
	"context"
	"cullsnap/internal/hiddenexec"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// gphoto2BatchSize limits how many photos wait in the staging folder.
	gphoto2BatchSize = 100

	// gphoto2StallTimeout ends a gphoto2 run that has stopped making progress. A
	// limit on the whole import would cut off large cards.
	gphoto2StallTimeout = 5 * time.Minute

	// gphoto2StagingName is the folder that importFromGphoto2 empties.
	gphoto2StagingName = "gphoto2 staging"
)

var (
	errGphoto2Stalled = errors.New("the device stopped responding")

	// gphoto2PortRe matches the port column of gphoto2 --auto-detect. Memory cards
	// are listed there too, with ports other than usb.
	gphoto2PortRe = regexp.MustCompile(`(?m)\s(usb:[0-9]+,[0-9]+)\s*$`)
)

// gphoto2Import copies the photos of one camera or phone with gphoto2.
//
// gphoto2 only ever writes numbered files into an empty staging folder; savePhoto
// moves them on. Letting it write to the import folder is not safe: it stops at,
// or overwrites, a photo whose name exists, and it follows "../" in a file name
// chosen by the device.
type gphoto2Import struct {
	binary       string
	cameraArgs   []string // selects the camera
	beforeRun    func(ctx context.Context)
	destDir      string
	stagingDir   string
	stallTimeout time.Duration

	taken           map[string]bool // see savePhoto
	imported        int
	failed          int
	failuresInARow  int
	photosOnDevice  int
	foldersOnDevice int
}

// importFromGphoto2 imports from the only camera or phone gphoto2 can see and
// returns how many photos are now imported, including those from earlier imports.
// beforeRun is called before every use of the device.
func importFromGphoto2(ctx context.Context, destDir, stagingDir string, beforeRun func(ctx context.Context)) (int, error) {
	staging, err := gphoto2Staging(stagingDir, destDir)
	if err != nil {
		return 0, err
	}
	binary, err := resolveSecureBinary("gphoto2")
	if err != nil {
		return 0, fmt.Errorf("gphoto2 not available: %w", err)
	}
	logger.Log.Info("device: importing via gphoto2", "binary", binary, "destDir", destDir)

	g := &gphoto2Import{
		binary:       binary,
		beforeRun:    beforeRun,
		destDir:      destDir,
		stagingDir:   staging,
		stallTimeout: gphoto2StallTimeout,
	}
	detected, err := g.run(ctx, "", "--auto-detect")
	if err != nil {
		return 0, fmt.Errorf("device: gphoto2 could not look for devices: %w", err)
	}
	port, err := gphoto2Port(detected)
	if err != nil {
		return 0, err
	}
	g.cameraArgs = []string{"--port", port}
	return g.importAll(ctx)
}

// gphoto2Staging returns the folder below stagingDir that downloads wait in. It
// is emptied with os.RemoveAll, so it is always a folder of its own, named for
// this purpose, and never one that overlaps the imported photos.
func gphoto2Staging(stagingDir, destDir string) (string, error) {
	if !filepath.IsAbs(stagingDir) {
		return "", fmt.Errorf("device: staging folder %q is not a full path", stagingDir)
	}
	staging := filepath.Join(stagingDir, gphoto2StagingName)
	for _, pair := range [][2]string{{destDir, staging}, {staging, destDir}} {
		overlap, err := imports.Contains(pair[0], pair[1])
		if err != nil {
			return "", fmt.Errorf("device: cannot check the staging folder: %w", err)
		}
		if overlap {
			return "", fmt.Errorf("device: staging folder %q overlaps the import folder %q", staging, destDir)
		}
	}
	return staging, nil
}

// gphoto2Port returns the port of the connected device. It refuses to choose
// between several, because photos would end up in another device's folder.
func gphoto2Port(autoDetect []byte) (string, error) {
	ports := gphoto2PortRe.FindAllSubmatch(autoDetect, -1)
	switch len(ports) {
	case 0:
		return "", errors.New("device: gphoto2 found no camera or phone — unlock it, allow file access or photo transfer (PTP), and try again")
	case 1:
		return string(ports[0][1]), nil
	default:
		return "", fmt.Errorf("device: gphoto2 found %d devices — connect only the one to import from and try again", len(ports))
	}
}

func (g *gphoto2Import) importAll(ctx context.Context) (int, error) {
	importMu.Lock()
	defer importMu.Unlock()
	g.taken = map[string]bool{}
	defer func() { _ = os.RemoveAll(g.stagingDir) }()

	dcimPaths, err := g.findDCIM(ctx)
	if err != nil {
		return 0, err
	}
	for _, dcimPath := range dcimPaths {
		if err := g.importDCIM(ctx, dcimPath); err != nil {
			return g.imported, err
		}
	}
	logger.Log.Info("device: gphoto2 import complete",
		"folders", g.foldersOnDevice, "photos", g.photosOnDevice, "imported", g.imported, "failed", g.failed)
	if g.failed > 0 {
		return g.imported, notImportedError(g.failed)
	}
	return g.imported, nil
}

// findDCIM returns the DCIM folder of every storage. Cameras and phones have one
// top folder per storage, such as /store_00010001; a few old cameras have none.
func (g *gphoto2Import) findDCIM(ctx context.Context) ([]string, error) {
	storages, err := g.listFolders(ctx, "/", "--no-recurse")
	if err != nil {
		return nil, fmt.Errorf("device: gphoto2 cannot read the device: %w", err)
	}
	var found []string
	for _, storage := range storages {
		if path.Base(storage) == "DCIM" {
			found = append(found, storage)
			continue
		}
		folders, err := g.listFolders(ctx, storage, "--no-recurse")
		if err != nil {
			return nil, fmt.Errorf("device: gphoto2 cannot read %q on the device: %w", storage, err)
		}
		for _, folder := range folders {
			if path.Base(folder) == "DCIM" {
				found = append(found, folder)
			}
		}
	}
	if len(found) == 0 {
		return nil, errNoDCIM
	}
	return found, nil
}

func (g *gphoto2Import) importDCIM(ctx context.Context, dcimPath string) error {
	subfolders, err := g.listFolders(ctx, dcimPath, "--recurse")
	if err != nil {
		return fmt.Errorf("device: gphoto2 cannot read %q on the device: %w", dcimPath, err)
	}
	for _, folder := range append([]string{dcimPath}, subfolders...) {
		g.foldersOnDevice++
		rel, err := filepath.Rel(dcimPath, folder)
		if err != nil || !filepath.IsLocal(rel) {
			if err := g.fail(folder, errors.New("unsafe folder name")); err != nil {
				return err
			}
			continue
		}
		if err := g.importFolder(ctx, folder, filepath.Join(g.destDir, rel)); err != nil {
			return err
		}
	}
	return nil
}

func (g *gphoto2Import) importFolder(ctx context.Context, folder, destDir string) error {
	output, err := g.run(ctx, "", "--quiet", "--no-recurse", "--folder", folder, "--list-files")
	if isFatal(ctx, err) {
		return err
	}
	if err != nil {
		return g.fail(folder, err)
	}
	total := len(outputLines(output))
	g.photosOnDevice += total
	if g.photosOnDevice > maxFileCount {
		return fmt.Errorf("device: too many files (limit is %d)", maxFileCount)
	}
	for first := 1; first <= total; first += gphoto2BatchSize {
		if err := g.importRange(ctx, folder, destDir, first, min(first+gphoto2BatchSize-1, total)); err != nil {
			return err
		}
	}
	return nil
}

// importRange imports the photos numbered first to last of a folder. gphoto2 stops
// at a photo it cannot read and skips unsupported ones without saying which, so a
// range that fails is halved until only the bad photos are left out.
func (g *gphoto2Import) importRange(ctx context.Context, folder, destDir string, first, last int) error {
	names, err := g.download(ctx, folder, first, last)
	if isFatal(ctx, err) {
		return err
	}
	if err != nil {
		if first == last {
			return g.fail(fmt.Sprintf("%s, photo %d", folder, first), err)
		}
		logger.Log.Debug("device: gphoto2 batch failed, trying smaller ones", "folder", folder, "first", first, "last", last, "error", err)
		middle := (first + last) / 2
		if err := g.importRange(ctx, folder, destDir, first, middle); err != nil {
			return err
		}
		return g.importRange(ctx, folder, destDir, middle+1, last)
	}

	for i, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := g.save(ctx, filepath.Join(g.stagingDir, strconv.Itoa(i+1)), destDir, name); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("device: import cancelled: %w", ctx.Err())
			}
			if err := g.fail(folder+"/"+name, err); err != nil {
				return err
			}
			continue
		}
		g.failuresInARow = 0
		g.imported++
	}
	logger.Log.Debug("device: gphoto2 import progress", "folder", folder, "last", last, "imported", g.imported)
	return nil
}

// download fetches a range of photos into the staging folder, where they are named
// 1, 2, 3 and so on, and returns their real names in that order. The names are
// listed by the same run, because numbers may change once the device is reopened.
func (g *gphoto2Import) download(ctx context.Context, folder string, first, last int) ([]string, error) {
	if err := os.RemoveAll(g.stagingDir); err != nil {
		return nil, fmt.Errorf("failed to empty staging folder: %w", err)
	}
	if err := os.MkdirAll(g.stagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create staging folder: %w", err)
	}
	output, err := g.run(ctx, g.stagingDir, "--quiet", "--no-recurse", "--folder", folder,
		"--filename", "%n", "--list-files", "--get-file", fmt.Sprintf("%d-%d", first, last))
	if err != nil {
		return nil, err
	}
	lines := outputLines(output)
	if len(lines) < last {
		return nil, fmt.Errorf("device lists %d photos, want at least %d", len(lines), last)
	}
	entries, err := os.ReadDir(g.stagingDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read staging folder: %w", err)
	}
	if want := last - first + 1; len(entries) != want {
		return nil, fmt.Errorf("gphoto2 downloaded %d photos, want %d", len(entries), want)
	}
	names := make([]string, 0, len(entries))
	for _, line := range lines[first-1 : last] {
		name, ok := strings.CutPrefix(line, folder+"/")
		if !ok {
			return nil, fmt.Errorf("unexpected gphoto2 output %q", line)
		}
		names = append(names, name)
	}
	return names, nil
}

func (g *gphoto2Import) save(ctx context.Context, staged, destDir, name string) error {
	// The device chooses the name, so it must not lead out of the folder.
	if name != filepath.Base(name) || !filepath.IsLocal(name) || name == "." {
		return errors.New("unsafe file name")
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return fmt.Errorf("failed to create import folder: %w", err)
	}
	// The photo is already on this computer, so comparing content costs little, and
	// gphoto2 sets the current time on photos whose device reports none.
	return savePhoto(ctx, staged, filepath.Join(destDir, name), g.taken, false)
}

// fail records a photo that was not imported and returns an error once so many fail
// in a row that the device must be gone.
func (g *gphoto2Import) fail(what string, cause error) error {
	logger.Log.Warn("device: failed to import", "path", what, "error", cause)
	g.failed++
	g.failuresInARow++
	if g.failuresInARow >= maxFailuresInARow {
		return fmt.Errorf("device: stopped after %d failures in a row: %w", g.failuresInARow, cause)
	}
	return nil
}

// listFolders returns the full paths of the folders below folder.
func (g *gphoto2Import) listFolders(ctx context.Context, folder, recurse string) ([]string, error) {
	output, err := g.run(ctx, "", "--quiet", recurse, "--folder", folder, "--list-folders")
	if err != nil {
		return nil, err
	}
	return outputLines(output), nil
}

// run executes gphoto2 in dir and returns its standard output. It is killed if
// neither its output nor the files in dir grow for stallTimeout.
func (g *gphoto2Import) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if g.beforeRun != nil {
		g.beforeRun(ctx)
	}
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	cmd := hiddenexec.CommandContext(runCtx, g.binary, append(append([]string{}, g.cameraArgs...), args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C") // keeps error messages in the log readable
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if dir != "" {
		go watchForStall(runCtx, dir, g.stallTimeout, func() { cancel(errGphoto2Stalled) })
	} else {
		timer := time.AfterFunc(g.stallTimeout, func() { cancel(errGphoto2Stalled) })
		defer timer.Stop()
	}

	logger.Log.Debug("device: running gphoto2", "args", args)
	if err := cmd.Run(); err != nil {
		if cause := context.Cause(runCtx); cause != nil {
			return nil, fmt.Errorf("device: gphoto2 was stopped: %w", cause)
		}
		logger.Log.Debug("device: gphoto2 failed", "args", args, "error", err, "stderr", stderr.String())
		return nil, fmt.Errorf("gphoto2 failed: %w (%s)", err, gphoto2Reason(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// watchForStall calls stop when the files in dir have not changed for timeout.
func watchForStall(ctx context.Context, dir string, timeout time.Duration, stop func()) {
	ticker := time.NewTicker(timeout / 10)
	defer ticker.Stop()
	lastFiles, lastBytes, lastChange := 0, int64(0), time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		files, size := 0, int64(0)
		_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil // renamed meanwhile; the next tick counts it
			}
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
				files++
				size += info.Size()
			}
			return nil
		})
		if files != lastFiles || size != lastBytes {
			lastFiles, lastBytes, lastChange = files, size, time.Now()
		} else if time.Since(lastChange) >= timeout {
			stop()
			return
		}
	}
}

// isFatal reports whether trying the next photo is pointless.
func isFatal(ctx context.Context, err error) bool {
	return err != nil && (ctx.Err() != nil || errors.Is(err, errGphoto2Stalled))
}

// gphoto2Reason picks the message out of gphoto2's error output, which is mostly
// advice on reporting bugs.
func gphoto2Reason(stderr string) string {
	for _, line := range outputLines([]byte(stderr)) {
		if reason := strings.Trim(line, "* "); strings.HasPrefix(reason, "Error (") {
			return reason
		}
	}
	return "no reason given"
}

func outputLines(output []byte) []string {
	var lines []string
	for line := range strings.Lines(string(output)) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
