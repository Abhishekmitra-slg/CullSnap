package vlm

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrSetupIncomplete means that a model was chosen but cannot run with the files
// on disk, so the user has to go through the setup again.
var ErrSetupIncomplete = errors.New("vlm: setup incomplete")

// InstallProgress reports how far an installation is. Stage is "runtime" while
// the engine downloads and "model" for the model files, which count as one download.
type InstallProgress struct {
	Stage      string
	Downloaded int64
	Total      int64
}

// engineRelease identifies the engine archive to install.
type engineRelease struct {
	url, sha256 string
	files       string // engineDigest of the installed files
}

// Install downloads and verifies everything that entry needs. Files that are
// already present and intact are kept, so it also repairs or updates a setup.
func Install(ctx context.Context, cullsnapDir string, entry ModelEntry, progress func(InstallProgress)) error {
	if !EngineSupported() {
		return fmt.Errorf("vlm: photo descriptions are not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return install(ctx, cullsnapDir, entry, engineRelease{url: LlamaServerDownloadURL(), sha256: LlamaServerSHA256(), files: llamaServerFilesDigest()}, progress)
}

func install(ctx context.Context, cullsnapDir string, entry ModelEntry, engine engineRelease, progress func(InstallProgress)) error {
	if logger.Log != nil {
		logger.Log.Debug("vlm: installing model", "model", entry.Name, "variant", entry.Variant)
	}
	// An empty hash would make the downloader skip verification.
	for _, sha := range append([]string{engine.sha256, engine.files}, modelHashes(entry)...) {
		if shouldSkipHashVerification(sha) {
			return fmt.Errorf("vlm: refusing to install %q without a checksum for every file", entry.Name)
		}
	}
	if err := os.MkdirAll(cullsnapDir, 0o755); err != nil {
		return fmt.Errorf("vlm: create data folder: %w", err)
	}
	if err := CheckDiskSpace(cullsnapDir, missingBytes(cullsnapDir, entry)); err != nil {
		return err
	}

	// The engine goes first: it is small, and a model is useless without it.
	if err := installEngine(ctx, cullsnapDir, engine, progress); err != nil {
		return err
	}

	var total, done int64
	for _, file := range entry.Files() {
		total += file.SizeBytes
	}
	for _, file := range entry.Files() {
		_, err := DownloadFileResumable(ctx, file.URL, ModelDownloadPath(cullsnapDir, file.Filename), file.SHA256,
			func(downloaded, _ int64) {
				progress(InstallProgress{Stage: "model", Downloaded: done + downloaded, Total: total})
			})
		if err != nil {
			return fmt.Errorf("vlm: download %s: %w", file.Filename, err)
		}
		rememberVerified(cullsnapDir, file)
		done += file.SizeBytes
		progress(InstallProgress{Stage: "model", Downloaded: done, Total: total})
	}
	return nil
}

func installEngine(ctx context.Context, cullsnapDir string, engine engineRelease, progress func(InstallProgress)) error {
	engineDir := LlamaServerDir(cullsnapDir)
	if err := verifyEngine(ctx, engineDir, engine.files); err != nil {
		if logger.Log != nil {
			logger.Log.Info("vlm: installing the engine", "reason", err)
		}
		archivePath := LlamaServerArchivePath(cullsnapDir)
		_, err := DownloadFileResumable(ctx, engine.url, archivePath, engine.sha256, func(downloaded, total int64) {
			progress(InstallProgress{Stage: "runtime", Downloaded: downloaded, Total: total})
		})
		if err != nil {
			return fmt.Errorf("vlm: download engine: %w", err)
		}
		if _, err := ExtractLlamaServer(archivePath, engineDir); err != nil {
			return err
		}
		if err := verifyEngine(ctx, engineDir, engine.files); err != nil {
			return err
		}
	}
	// Leftovers only waste disk space, so they are not worth failing for. This
	// also covers the archive that was just extracted.
	if err := RemoveOldLlamaServers(cullsnapDir); err != nil && logger.Log != nil {
		logger.Log.Warn("vlm: could not remove old engine files", "error", err)
	}
	return nil
}

func modelHashes(entry ModelEntry) []string {
	files := entry.Files()
	hashes := make([]string, len(files))
	for i := range files {
		hashes[i] = files[i].SHA256
	}
	return hashes
}

// missingBytes returns how much of the model still has to be downloaded. Without
// subtracting what is there, a nearly finished download could not be resumed on
// a disk that has just enough room left for it.
func missingBytes(cullsnapDir string, entry ModelEntry) int64 {
	var missing int64
	for _, file := range entry.Files() {
		path := ModelDownloadPath(cullsnapDir, file.Filename)
		var present int64
		for _, candidate := range []string{path, path + ".partial"} {
			if info, err := os.Stat(candidate); err == nil {
				present = max(present, info.Size())
			}
		}
		missing += max(0, file.SizeBytes-present)
	}
	return missing
}

// OpenModel returns a provider for a model that Install has set up, without
// starting it. Name and backend may come from saved settings, so they are only
// used to look up the registry. Any problem with the files is reported as
// ErrSetupIncomplete here, where the user can be told what to do, rather than as
// an engine failure in the middle of an analysis. onCheck follows the check of the
// model files, which can take minutes when the engine starts. It may be nil.
func OpenModel(cullsnapDir, name, backend string, onCheck CheckProgress) (VLMProvider, ModelEntry, error) {
	entry, ok := LookupModel(name, backend)
	if !ok || !entry.Available {
		return nil, ModelEntry{}, fmt.Errorf("%w: model %q (%s) is not available", ErrSetupIncomplete, name, backend)
	}
	if err := checkModelFiles(cullsnapDir, entry); err != nil {
		return nil, ModelEntry{}, err
	}
	if entry.Backend == "mlx" {
		return NewMLXBackend(MLXVenvPath(cullsnapDir), MLXModelPath(cullsnapDir, entry.Filename), entry), entry, nil
	}
	if !LlamaServerRuntimeReady(cullsnapDir) {
		return nil, ModelEntry{}, fmt.Errorf("%w: the current engine is not installed", ErrSetupIncomplete)
	}
	server := NewLlamaCppBackend(LlamaServerBinaryPath(cullsnapDir), ModelDownloadPath(cullsnapDir, entry.Filename), entry)
	server.recordDir = filepath.Join(cullsnapDir, engineRecordDir)
	server.verify = func(ctx context.Context) error {
		if err := verifyEngine(ctx, LlamaServerDir(cullsnapDir), llamaServerFilesDigest()); err != nil {
			return err
		}
		return verifyModels(ctx, cullsnapDir, entry.Files(), onCheck)
	}
	return server, entry, nil
}

// checkModelFiles compares sizes only, because it runs when the app starts. The
// content is checked before the engine loads it, see verifyModels.
func checkModelFiles(cullsnapDir string, entry ModelEntry) error {
	for _, file := range entry.Files() {
		info, err := os.Stat(ModelDownloadPath(cullsnapDir, file.Filename))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrSetupIncomplete, err)
		}
		if !info.Mode().IsRegular() || info.Size() != file.SizeBytes {
			return fmt.Errorf("%w: %s is %d bytes, want %d", ErrSetupIncomplete, file.Filename, info.Size(), file.SizeBytes)
		}
	}
	return nil
}

// RemoveModels deletes all downloaded GGUF models, unfinished downloads of them
// and the record of their checks. Other files in the models folder belong to the face detection features.
func RemoveModels(cullsnapDir string) error {
	dir := filepath.Join(cullsnapDir, modelSubdir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("vlm: list models: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		if entry.Name() != verifiedModelsFile && filepath.Ext(strings.TrimSuffix(entry.Name(), ".partial")) != ".gguf" {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			errs = append(errs, fmt.Errorf("vlm: remove model file: %w", err))
		}
	}
	return errors.Join(errs...)
}
