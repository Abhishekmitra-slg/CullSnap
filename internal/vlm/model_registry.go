package vlm

import (
	"cullsnap/internal/logger"
	"fmt"
	"runtime"
	"slices"
)

// UnreleasedMLXSentinel marks MLX entries whose download pipeline is not yet
// implemented. ModelEntry.Available is false for these entries, and the
// placeholder-hash CI test accepts this sentinel as a documented stub.
// Tracked by the MLX download redesign follow-up issue.
const UnreleasedMLXSentinel = "UNRELEASED_MLX_PENDING_DOWNLOAD_REDESIGN"

// ModelFile is one downloadable artifact of a model. SizeBytes is exact: it is
// what tells a complete file from an outdated one at startup, where hashing
// several gigabytes would be too slow.
type ModelFile struct {
	URL       string
	SHA256    string
	SizeBytes int64
	Filename  string // Local filename under ~/.cullsnap/models/
}

// ModelEntry describes a downloadable VLM model variant.
//
// Available indicates whether the entry is ready for end-user provisioning.
// MLX entries are currently Available=false because their download pipeline
// requires multi-file HF repo fetches that DownloadFileResumable cannot express.
// User-facing selection (ModelsForTier) excludes unavailable entries.
type ModelEntry struct {
	Name      string       // e.g. "gemma-4-e4b-it"
	Variant   string       // e.g. "Q4_K_M", "mlx-4bit"
	Format    string       // "gguf" or "mlx"
	Backend   string       // "llamacpp" or "mlx"
	URL       string       // Download URL (HuggingFace)
	SHA256    string       // Expected hex SHA256 of the downloaded artifact
	SizeBytes int64        // Size of the main file: exact for available entries
	RAMUsage  int64        // Approximate runtime RAM usage in bytes
	MinTier   HardwareTier // Minimum hardware tier required
	Filename  string       // Local filename under ~/.cullsnap/models/
	Available bool         // False when the backend's download path is not yet wired up
	Projector ModelFile    // Image encoder; without it llama.cpp serves the model as text-only
}

// Files returns every artifact that must be on disk before the model can run.
func (e ModelEntry) Files() []ModelFile {
	files := []ModelFile{{URL: e.URL, SHA256: e.SHA256, SizeBytes: e.SizeBytes, Filename: e.Filename}}
	if e.Projector.Filename != "" {
		files = append(files, e.Projector)
	}
	return files
}

// builtinModels is the static registry of supported Gemma 4 VLM models.
//
// GGUF URLs name an exact repository revision, never a branch: the publisher
// replaces files on "main", which breaks every download pinned to an old hash.
// SHA256 values are the Git LFS object IDs of that revision.
// MLX entries remain in the registry for backend coverage but are marked
// Available=false until the MLX download pipeline redesign lands.
var builtinModels = []ModelEntry{
	{
		Name:      "gemma-4-e4b-it",
		Variant:   "Q4_K_M",
		Format:    "gguf",
		Backend:   "llamacpp",
		URL:       "https://huggingface.co/unsloth/gemma-4-E4B-it-GGUF/resolve/bfc15c382204943c3a8fff0c750b94ae2364d7a3/gemma-4-E4B-it-Q4_K_M.gguf",
		SHA256:    "85a896a047553e842f25297ee5b031d64ff30147d9c4af17b1e4b394cd1fab87",
		SizeBytes: 4_977_171_584,
		RAMUsage:  7_600_000_000,
		MinTier:   TierCapable,
		Filename:  "gemma-4-e4b-it-Q4_K_M.gguf",
		Available: true,
		Projector: ModelFile{
			URL:       "https://huggingface.co/unsloth/gemma-4-E4B-it-GGUF/resolve/bfc15c382204943c3a8fff0c750b94ae2364d7a3/mmproj-F16.gguf",
			SHA256:    "ddf46c21d7078e95338cfc22306b19b276a29a5ad089023449dd54d4b6170a51",
			SizeBytes: 990_372_672,
			Filename:  "gemma-4-e4b-it-mmproj-F16.gguf",
		},
	},
	{
		Name:      "gemma-4-e4b-it",
		Variant:   "mlx-4bit",
		Format:    "mlx",
		Backend:   "mlx",
		URL:       "https://huggingface.co/unsloth/gemma-4-E4B-it-mlx-4bit",
		SHA256:    UnreleasedMLXSentinel,
		SizeBytes: 2_600_000_000,
		RAMUsage:  3_000_000_000,
		MinTier:   TierCapable,
		Filename:  "gemma-4-e4b-it-mlx-4bit",
		Available: false,
	},
	{
		Name:      "gemma-4-e2b-it",
		Variant:   "Q4_K_M",
		Format:    "gguf",
		Backend:   "llamacpp",
		URL:       "https://huggingface.co/unsloth/gemma-4-E2B-it-GGUF/resolve/0314792d7f1f7e229411f620751375812bb9faf2/gemma-4-E2B-it-Q4_K_M.gguf",
		SHA256:    "740185b21d22ceb83a11c3aa62ad5842ef32c70f6096d756bbee85a1e4ec34b8",
		SizeBytes: 3_106_738_272,
		RAMUsage:  5_700_000_000,
		MinTier:   TierBasic,
		Filename:  "gemma-4-e2b-it-Q4_K_M.gguf",
		Available: true,
		Projector: ModelFile{
			URL:       "https://huggingface.co/unsloth/gemma-4-E2B-it-GGUF/resolve/0314792d7f1f7e229411f620751375812bb9faf2/mmproj-F16.gguf",
			SHA256:    "140be8d7849741f88c50757d529b84373ee8e27052cc2236855b537f4a8215fa",
			SizeBytes: 985_654_080,
			Filename:  "gemma-4-e2b-it-mmproj-F16.gguf",
		},
	},
	{
		Name:      "gemma-4-e2b-it",
		Variant:   "mlx-4bit",
		Format:    "mlx",
		Backend:   "mlx",
		URL:       "https://huggingface.co/unsloth/gemma-4-E2B-it-mlx-4bit",
		SHA256:    UnreleasedMLXSentinel,
		SizeBytes: 1_400_000_000,
		RAMUsage:  1_600_000_000,
		MinTier:   TierBasic,
		Filename:  "gemma-4-e2b-it-mlx-4bit",
		Available: false,
	},
}

// LocalBackends names the engines that run models on this computer.
func LocalBackends() []string { return []string{llamaCppBackendName, "mlx"} }

// LocalModelNames lists the models that the local engines run.
func LocalModelNames() []string {
	var names []string
	for i := range builtinModels {
		if name := builtinModels[i].Name; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// llamaServerRelease is the pinned llama.cpp build. It names the archive's root
// folder and our install folder, so changing it installs the new build beside the
// old one instead of over it. It must support every model above (Gemma 4 needs
// its own architecture and "mtmd" image support) and ship all platforms below:
// later stable releases no longer include Intel Macs.
const llamaServerRelease = "llama-b12977"

const llamaServerBaseURL = "https://github.com/ggml-org/llama.cpp/releases/download/b12977/"

// llamaServerURLs maps "GOOS/GOARCH" to the llama.cpp release download URL.
var llamaServerURLs = map[string]string{
	"darwin/arm64": llamaServerBaseURL + llamaServerRelease + "-bin-macos-arm64.tar.gz",
	"darwin/amd64": llamaServerBaseURL + llamaServerRelease + "-bin-macos-x64.tar.gz",
	"linux/amd64":  llamaServerBaseURL + llamaServerRelease + "-bin-ubuntu-x64.tar.gz",
}

// llamaServerSHA256s holds the lowercase hex SHA256 of each release archive,
// keyed by "GOOS/GOARCH".
var llamaServerSHA256s = map[string]string{
	"darwin/arm64": "3eca6041c3a4e1a42c56136c34b88c55f5dc52028b8947f3e688548de1d7b1c9",
	"darwin/amd64": "3c8fd1a9910907f13bb47481499222bad2ad47d23772347cb1c16663ace83a0f",
	"linux/amd64":  "59087e9af2e630a53bc41949c297b69a34d8c2b5aa6b60e1aa1fe11804d0a76b",
}

// llamaServerFilesDigests holds the engineDigest of each installed release, keyed
// by "GOOS/GOARCH". It is checked every time before the engine runs. When the
// build changes, TestPinnedEngineFiles can print the new values.
var llamaServerFilesDigests = map[string]string{
	"darwin/arm64": "ef6cfb25c543bd241a35c26a1162d303adabf7cd5c69fa93b7e9999e79cebf34",
	"darwin/amd64": "763d1fc30fa62adea2a19902778a3bdf78e26af303389f6caedfed087b2bd1b7",
	"linux/amd64":  "4a62274875160aa903326ea44a426ab28ff4c652cacd4180f6b3fbd8deb210aa",
}

// LookupModel returns the ModelEntry matching name and backend.
// Returns entries regardless of their Available flag so callers that need to
// inspect unavailable backends (tests, diagnostics) can still reach them.
// Callers that intend to provision a model must check ModelEntry.Available.
func LookupModel(name, backend string) (ModelEntry, bool) {
	if logger.Log != nil {
		logger.Log.Debug("vlm: looking up model", "name", name, "backend", backend)
	}

	for i := range builtinModels {
		m := &builtinModels[i]
		if m.Name == name && m.Backend == backend {
			if logger.Log != nil {
				logger.Log.Debug("vlm: model found",
					"name", m.Name, "variant", m.Variant, "available", m.Available)
			}
			return *m, true
		}
	}

	if logger.Log != nil {
		logger.Log.Debug("vlm: model not found", "name", name, "backend", backend)
	}
	return ModelEntry{}, false
}

// ModelsForTier returns all Available models whose MinTier is <= tier.
// Unavailable entries (backends whose download pipeline is not yet wired up)
// are excluded because this feeds user-facing selection.
// TierLegacy always returns an empty slice since VLM is disabled at that tier.
func ModelsForTier(tier HardwareTier) []ModelEntry {
	if logger.Log != nil {
		logger.Log.Debug("vlm: filtering models for tier", "tier", tier.String())
	}

	if tier == TierLegacy {
		if logger.Log != nil {
			logger.Log.Debug("vlm: TierLegacy — returning no models")
		}
		return nil
	}

	result := make([]ModelEntry, 0, len(builtinModels))
	for i := range builtinModels {
		m := &builtinModels[i]
		if !m.Available {
			continue
		}
		if m.MinTier <= tier {
			result = append(result, *m)
		}
	}

	if logger.Log != nil {
		logger.Log.Debug("vlm: models available for tier", "count", len(result), "tier", tier.String())
	}
	return result
}

// AllModels returns a copy of the full builtin model registry, including
// unavailable entries. Intended for diagnostic tools and registry tests.
func AllModels() []ModelEntry {
	if logger.Log != nil {
		logger.Log.Debug("vlm: returning all models", "count", len(builtinModels))
	}
	out := make([]ModelEntry, len(builtinModels))
	copy(out, builtinModels)
	return out
}

// LlamaServerDownloadURL returns the llama-server binary download URL for the
// current runtime OS and architecture. Returns an empty string with a log warning
// if the platform is not supported.
func LlamaServerDownloadURL() string {
	key := fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)
	url, ok := llamaServerURLs[key]
	if !ok {
		if logger.Log != nil {
			logger.Log.Warn("vlm: no llama-server download URL for platform", "platform", key)
		}
		return ""
	}
	if logger.Log != nil {
		logger.Log.Debug("vlm: llama-server download URL resolved", "platform", key, "url", url)
	}
	return url
}

// EngineSupported reports whether an inference engine can be installed on this
// platform. The UI checks it before offering a multi-gigabyte model download
// that could never run.
func EngineSupported() bool {
	_, ok := llamaServerURLs[runtime.GOOS+"/"+runtime.GOARCH]
	return ok
}

// LlamaServerSHA256 returns the expected SHA256 digest of the llama-server
// release archive for the current runtime OS and architecture. Returns an empty
// string and logs a warning when the platform is not in the registry — callers
// must treat that as a fatal provisioning error, not a verification skip.
func LlamaServerSHA256() string {
	key := fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)
	sha, ok := llamaServerSHA256s[key]
	if !ok {
		if logger.Log != nil {
			logger.Log.Warn("vlm: no llama-server SHA256 for platform", "platform", key)
		}
		return ""
	}
	if logger.Log != nil {
		logger.Log.Debug("vlm: llama-server SHA256 resolved", "platform", key)
	}
	return sha
}

// llamaServerFilesDigest returns the engineDigest for the current platform, or ""
// if there is no engine for it, which verifyEngine rejects.
func llamaServerFilesDigest() string {
	return llamaServerFilesDigests[runtime.GOOS+"/"+runtime.GOARCH]
}

// LlamaServerPlatforms returns the sorted list of "GOOS/GOARCH" keys for which
// llama-server binaries are registered. Used by the placeholder-hash CI test
// to scan every platform hash, independent of the host we happen to test on.
func LlamaServerPlatforms() []string {
	keys := make([]string, 0, len(llamaServerURLs))
	for k := range llamaServerURLs {
		keys = append(keys, k)
	}
	return keys
}

// LlamaServerSHA256For returns the SHA256 digest registered for the given
// "GOOS/GOARCH" key, regardless of the runtime platform. Returns false when
// the platform is not in the registry.
func LlamaServerSHA256For(platform string) (string, bool) {
	sha, ok := llamaServerSHA256s[platform]
	return sha, ok
}
