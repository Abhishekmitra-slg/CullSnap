package model

import "time"

// Photo represents a single image file.
type Photo struct {
	Path          string
	ThumbnailPath string // Cached thumbnail for fast grid display
	Width         int
	Height        int
	Size          int64
	TakenAt       time.Time

	// Video Support
	IsVideo   bool    // True if media is a video
	Duration  float64 // Total video duration in seconds
	TrimStart float64 // Clipping start point in seconds
	TrimEnd   float64 // Clipping end point in seconds

	// RAW Support
	IsRAW          bool   `json:"isRAW"`          // True if file is a RAW format
	RAWFormat      string `json:"rawFormat"`      // "CR3", "ARW", "NEF", etc.
	CompanionPath  string `json:"companionPath"`  // Path to RAW+JPEG pair companion
	IsRAWCompanion bool   `json:"isRAWCompanion"` // True if this JPEG has a RAW companion
}

// Session represents a culling session.
type Session struct {
	ID        string
	CreatedAt time.Time
	Name      string
}

// ExportFailure describes one file that could not be exported.
type ExportFailure struct {
	Path   string `json:"path"`   // Source path of the file
	Reason string `json:"reason"` // Error text shown to the user
}

// ExportResult reports the outcome of every file in an export. Failures are data
// rather than an error because Wails drops the return value when a bound method
// returns an error, and the UI needs both lists.
type ExportResult struct {
	Exported []string        `json:"exported"` // Source paths exported successfully
	Failures []ExportFailure `json:"failures"` // Files that could not be exported
	Contents ExportContents  `json:"contents"` // What arrived, by kind
	Stopped  bool            `json:"stopped"`  // The user stopped the export
}

// ExportOptions choose which files of a shot come along with a picked photo in an
// export. A picked file is always exported, whatever they say.
type ExportOptions struct {
	Sidecars  bool `json:"sidecars"`  // edit files such as .xmp, each with the file it belongs to
	LiveVideo bool `json:"liveVideo"` // the video of a Live Photo
	RAW       bool `json:"raw"`       // the RAW file of a picked JPEG or HEIC
	// PickedWith names, for a photo that the window shows as one with its RAW file,
	// that file. Exporting the photo ends the pick of both, also if the RAW stays
	// behind.
	PickedWith map[string]string `json:"pickedWith,omitempty"`
}

// ExportCount is a number of files and their size.
type ExportCount struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// ExportContents counts the files of an export by what they are, so that the window
// can say what comes along with the picked photos.
type ExportContents struct {
	Picked     ExportCount `json:"picked"`
	Sidecars   ExportCount `json:"sidecars"`
	LiveVideos ExportCount `json:"liveVideos"`
	RAWs       ExportCount `json:"raws"` // RAW files that were not picked themselves
}

// ExportProgress says how far a running export is.
type ExportProgress struct {
	Photos     int   `json:"photos"` // picked files that are done, failed ones included
	Files      int   `json:"files"`
	TotalFiles int   `json:"totalFiles"`
	Bytes      int64 `json:"bytes"` // sizes of the sources, so trimmed videos count in full
	TotalBytes int64 `json:"totalBytes"`
}
