package vlm

import (
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// verifiedModelsFile remembers which model files were checked, in the models folder.
const verifiedModelsFile = "vlm-verified.json"

// engineDigest returns one SHA-256 over the names and contents of everything in
// the engine folder. One digest for the whole folder also notices files that were
// added, which matters because the engine loads every library it finds there that
// is named like one of its own.
func engineDigest(ctx context.Context, dir string) (string, error) {
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		return "", fmt.Errorf("vlm: list engine files: %w", err)
	}
	total := sha256.New()
	for _, entry := range entries {
		name := entry.Name()
		if name == ".DS_Store" { // Finder adds it when the user looks into the folder.
			continue
		}
		path := filepath.Join(dir, name)
		var kind, content string
		switch entry.Type() {
		case 0:
			kind = "file"
			content, err = hashFile(ctx, path)
		case os.ModeSymlink:
			kind = "link"
			content, err = os.Readlink(path)
		default:
			return "", fmt.Errorf("vlm: unexpected %s in the engine folder: %s", entry.Type(), name)
		}
		if err != nil {
			return "", fmt.Errorf("vlm: read engine file: %w", err)
		}
		total.Write([]byte(name + "\x00" + kind + "\x00" + content + "\n"))
	}
	return hex.EncodeToString(total.Sum(nil)), nil
}

// verifyEngine returns nil only if dir holds exactly the files of the pinned build.
func verifyEngine(ctx context.Context, dir, wantDigest string) error {
	if shouldSkipHashVerification(wantDigest) {
		return errors.New("vlm: no checksum for the engine files on this platform")
	}
	start := time.Now()
	got, err := engineDigest(ctx, dir)
	if err != nil {
		return err
	}
	if got != wantDigest {
		return fmt.Errorf("vlm: engine files in %s have digest %s, want %s", dir, got, wantDigest)
	}
	if logger.Log != nil {
		logger.Log.Debug("vlm: engine files verified", "dir", dir, "took", time.Since(start))
	}
	return nil
}

// verifiedModel describes a model file at the time its content was checked.
type verifiedModel struct {
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"` // nanoseconds, exact enough to notice any rewrite
}

func describeModel(path, sha string) (verifiedModel, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return verifiedModel{}, fmt.Errorf("vlm: check model file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return verifiedModel{}, fmt.Errorf("vlm: model file %s is not a regular file", path)
	}
	return verifiedModel{SHA256: sha, Size: info.Size(), ModTime: info.ModTime().UnixNano()}, nil
}

// verifyModels checks the content of the model files. Reading gigabytes takes many
// seconds, so a file is only read if its size or date differs from the last check.
// A change that keeps both is therefore not noticed. onProgress may be nil.
func verifyModels(ctx context.Context, cullsnapDir string, files []ModelFile, onProgress CheckProgress) error {
	known := loadVerifiedModels(cullsnapDir)
	var unread []ModelFile
	var states []verifiedModel
	progress := checkProgress{report: onProgress, last: -1}
	for _, file := range files {
		if shouldSkipHashVerification(file.SHA256) {
			return fmt.Errorf("vlm: no checksum for model file %s", file.Filename)
		}
		path := ModelDownloadPath(cullsnapDir, file.Filename)
		before, err := describeModel(path, file.SHA256)
		if err != nil {
			return err
		}
		if known[file.Filename] == before {
			continue
		}
		unread = append(unread, file)
		states = append(states, before)
		progress.total += before.Size
	}
	if len(unread) == 0 {
		return nil
	}

	progress.show()
	defer progress.finish() // also after a failure, so that nothing shows a check that is over
	for i, file := range unread {
		if logger.Log != nil {
			logger.Log.Info("vlm: checking model file, because it is new or was changed", "file", file.Filename)
		}
		start := time.Now()
		got, err := hashFileTo(ctx, ModelDownloadPath(cullsnapDir, file.Filename), &progress)
		if err != nil {
			return fmt.Errorf("vlm: read model file: %w", err)
		}
		if !strings.EqualFold(got, file.SHA256) {
			return fmt.Errorf("vlm: model file %s has SHA-256 %s, want %s", file.Filename, got, file.SHA256)
		}
		if logger.Log != nil {
			logger.Log.Debug("vlm: model file verified", "file", file.Filename, "took", time.Since(start))
		}
		// The state before, not now: a change while reading has to be noticed next time.
		known[file.Filename] = states[i]
		saveVerifiedModels(cullsnapDir, known)
	}
	return nil
}

// rememberVerified records a model file whose content was checked by the download.
func rememberVerified(cullsnapDir string, file ModelFile) {
	state, err := describeModel(ModelDownloadPath(cullsnapDir, file.Filename), file.SHA256)
	if err != nil {
		if logger.Log != nil {
			logger.Log.Warn("vlm: could not record the model check", "error", err)
		}
		return
	}
	known := loadVerifiedModels(cullsnapDir)
	known[file.Filename] = state
	saveVerifiedModels(cullsnapDir, known)
}

func verifiedModelsPath(cullsnapDir string) string {
	return filepath.Join(cullsnapDir, modelSubdir, verifiedModelsFile)
}

// loadVerifiedModels returns an empty record if there is none or it is damaged,
// which only means that the models are read again.
func loadVerifiedModels(cullsnapDir string) map[string]verifiedModel {
	known := make(map[string]verifiedModel)
	data, err := os.ReadFile(verifiedModelsPath(cullsnapDir))
	if err == nil {
		err = json.Unmarshal(data, &known)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if logger.Log != nil {
			logger.Log.Warn("vlm: ignoring the record of checked models", "error", err)
		}
		return make(map[string]verifiedModel)
	}
	if known == nil { // the file holds "null"
		known = make(map[string]verifiedModel)
	}
	return known
}

// saveVerifiedModels only logs a failure: without the record, the models are read
// again at the next start, which is slow but safe.
func saveVerifiedModels(cullsnapDir string, known map[string]verifiedModel) {
	data, err := json.Marshal(known)
	if err == nil {
		err = os.WriteFile(verifiedModelsPath(cullsnapDir), data, 0o600)
	}
	if err != nil && logger.Log != nil {
		logger.Log.Warn("vlm: could not save the record of checked models", "error", err)
	}
}

// CheckProgress is told how much of the model files has been read, in percent. The
// last call is always 100, also if the check failed.
type CheckProgress func(percent int)

// checkProgress counts the bytes written to it and reports each full percent once.
type checkProgress struct {
	report      CheckProgress
	done, total int64
	last        int
}

func (p *checkProgress) Write(data []byte) (int, error) {
	p.done += int64(len(data))
	p.show()
	return len(data), nil
}

func (p *checkProgress) show() {
	if p.total <= 0 {
		return
	}
	// 100 is kept for the end. Reading is over then, but not yet the comparison.
	p.set(int(min(p.done*100/p.total, 99)))
}

func (p *checkProgress) finish() { p.set(100) }

func (p *checkProgress) set(percent int) {
	if p.report != nil && percent != p.last {
		p.last = percent
		p.report(percent)
	}
}

// contextReader ends a long read when ctx is cancelled.
type contextReader struct {
	ctx context.Context //nolint:containedctx // lives only as long as one hashFile call
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func hashFile(ctx context.Context, path string) (string, error) {
	return hashFileTo(ctx, path, io.Discard)
}

// hashFileTo also writes what it reads to progress.
func hashFileTo(ctx context.Context, path string, progress io.Writer) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only file close

	h := sha256.New()
	if _, err := io.CopyBuffer(io.MultiWriter(h, progress), contextReader{ctx, f}, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
