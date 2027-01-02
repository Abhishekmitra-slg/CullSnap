package app

import (
	"cullsnap/internal/paths"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const defaultCloudCacheMB = 10240 // 10 GB

// SystemProbe holds detected hardware and OS capabilities.
type SystemProbe struct {
	OS          string `json:"OS"`
	Arch        string `json:"Arch"`
	CPUs        int    `json:"CPUs"`
	RAMMB       int    `json:"RAMMB"`
	FDSoftLimit uint64 `json:"FDSoftLimit"`
	FFmpegReady bool   `json:"FFmpegReady"`
	StorageHint string `json:"StorageHint"`
}

// AppConfig holds all runtime-tunable performance parameters.
type AppConfig struct {
	MaxConnections       int         `json:"maxConnections"`
	ThumbnailWorkers     int         `json:"thumbnailWorkers"`
	ScannerWorkers       int         `json:"scannerWorkers"`
	ServerIdleTimeoutSec int         `json:"serverIdleTimeoutSec"`
	CacheDir             string      `json:"cacheDir"`
	AutoUpdate           string      `json:"autoUpdate"` // "off", "notify", "auto"
	UseNativeSips        bool        `json:"useNativeSips"`
	MaxCloudCacheMB      int         `json:"maxCloudCacheMB"`
	AIScoringEnabled     bool        `json:"aiScoringEnabled"`
	AIProvider           string      `json:"aiProvider"` // "local" or "cloud"
	ImportsDir           string      `json:"importsDir"` // "" means the default folder
	KeepAIEngineRunning  bool        `json:"keepAIEngineRunning"`
	RatingsInXMP         bool        `json:"ratingsInXMP"`     // save star ratings in .xmp files beside the photos
	ExportSidecars       bool        `json:"exportSidecars"`   // .xmp files come along with an export
	ExportLiveVideo      bool        `json:"exportLiveVideo"`  // so does the video of a Live Photo
	ExportRAW            bool        `json:"exportRAW"`        // and the RAW of a picked JPEG or HEIC
	ExportDatePrefix     bool        `json:"exportDatePrefix"` // exported names start with the date taken
	Probe                SystemProbe `json:"probe"`
}

// DeriveDefaults calculates optimal AppConfig values from a SystemProbe.
func DeriveDefaults(probe SystemProbe, layout paths.Layout) AppConfig {
	cfg := AppConfig{Probe: probe}

	maxConn := probe.CPUs * 4
	if probe.FDSoftLimit > 0 {
		fdCap := int(probe.FDSoftLimit / 4)
		if maxConn > fdCap {
			maxConn = fdCap
		}
	}
	if maxConn > 50 {
		maxConn = 50
	}
	if maxConn < 10 {
		maxConn = 10
	}
	cfg.MaxConnections = maxConn

	tw := probe.CPUs
	if tw < 2 {
		tw = 2
	}
	if tw > 8 {
		tw = 8
	}
	cfg.ThumbnailWorkers = tw

	sw := probe.CPUs / 2
	if sw < 1 {
		sw = 1
	}
	if sw > 4 {
		sw = 4
	}
	cfg.ScannerWorkers = sw

	if probe.OS == "windows" {
		cfg.ServerIdleTimeoutSec = 60
	} else {
		cfg.ServerIdleTimeoutSec = 30
	}

	cfg.CacheDir = layout.Thumbs()

	cfg.AutoUpdate = "notify"

	cfg.UseNativeSips = runtime.GOOS == "darwin"
	cfg.MaxCloudCacheMB = defaultCloudCacheMB
	cfg.AIProvider = "local"
	cfg.ExportSidecars = true
	cfg.ExportLiveVideo = true

	cfg.RatingsInXMP = true
	return cfg
}

func detectStorageHint() string {
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("diskutil", "info", "/").Output()
		if err != nil {
			return "unknown"
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "Solid State:") {
				if strings.Contains(line, "Yes") {
					return "SSD"
				}
				return "HDD"
			}
		}
		return "unknown"
	case "linux":
		// ROTA: 0 = SSD, 1 = HDD.
		out, err := exec.Command("lsblk", "-no", "ROTA", "/").Output()
		if err != nil {
			return "unknown"
		}
		if strings.TrimSpace(string(out)) == "0" {
			return "SSD"
		}
		return "HDD"
	default:
		return "unknown"
	}
}

// RunSystemProbe collects hardware and OS information. Pass video.FFmpegPath(),
// which is empty when FFmpeg failed verification, so that a file CullSnap refuses
// to run is not reported as available.
func RunSystemProbe(ffmpegPath string) SystemProbe {
	probe := SystemProbe{
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		CPUs:        runtime.NumCPU(),
		StorageHint: detectStorageHint(),
	}
	probe.RAMMB = detectRAMMB()
	probe.FDSoftLimit = detectFDLimit()
	if _, err := os.Stat(ffmpegPath); err == nil {
		probe.FFmpegReady = true
	}
	return probe
}
