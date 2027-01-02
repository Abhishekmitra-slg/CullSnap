package actions

import (
	"context"
	"cullsnap/internal/jobs"
)

// Library is what the tools read of CullSnap. The app fills it. Its methods are
// called from several goroutines, each with the folder or a file of the caller's
// own folder.
//
// Nothing here gives a person's name: people are numbers.
type Library interface {
	// Photos lists the folder as the window shows it.
	Photos(ctx context.Context, dir string) (Listing, error)
	// Scores returns what the analysis measured, by file.
	Scores(ctx context.Context, dir string) (map[string]Score, error)
	// People returns who is on each file, as the numbers of the people who are
	// not hidden.
	People(ctx context.Context, dir string) (map[string][]int, error)
	// Groups returns the groups of similar shots, by file.
	Groups(ctx context.Context, dir string) (map[string]Group, error)
	// Opinion returns everything the AI says about one file, or nil.
	Opinion(ctx context.Context, path string) (*Opinion, error)
	// Exposure returns how a file was taken; what is not known is left empty.
	Exposure(ctx context.Context, path string) (Taken, error)
	// Picture returns a smaller copy of a photo that may leave the computer:
	// made from its pixels alone, without the file's details. A link in the folder
	// is followed, as the window follows it: "only this folder" is about what the
	// folder shows, not about where its files lie.
	Picture(ctx context.Context, path string) (Picture, error)
	// Jobs returns what the window's list of background work holds.
	Jobs() []jobs.Job
	// Instructions is the person's own text about how they judge photos.
	Instructions(ctx context.Context) (string, error)
	// CanAnalyze says what the analysis can do on this computer.
	CanAnalyze(ctx context.Context) Analyses
	// Faces returns the faces of one file, cut at its real pixels, the largest
	// first, as copies that may leave the computer.
	Faces(ctx context.Context, dir, path string) (faces []Face, total int, err error)
	// Rankings returns the order of each person's photos, of the people who are
	// not hidden.
	Rankings(ctx context.Context, dir string) ([]Ranking, error)
	// StartAnalysis analyzes on this computer what of a folder is not analyzed
	// yet. While any analysis runs it is an *Error with CodeBusy, as a new one
	// would stop that. stop ends this one and reports whether it still ran.
	StartAnalysis(ctx context.Context, dir string) (stop func() bool, err error)
	// PaidAnalysisReady reports whether the person has set up a provider that
	// a paid analysis would use.
	PaidAnalysisReady(ctx context.Context) (bool, error)
	// RatingConflicts returns the files whose stars differ from their .xmp
	// file and wait for the person to say which count.
	RatingConflicts(ctx context.Context, dir string) ([]string, error)
	// Shoots returns the recent folders, the newest first.
	Shoots(ctx context.Context) ([]Shoot, error)
	// Settings returns the settings that may be asked for, with their values.
	Settings(ctx context.Context) (map[string]string, error)
	// FindSimilar searches a folder for similar shots. It is an *Error while
	// another search or move runs, and where the person has chosen which shots
	// of an earlier search stay. stop is as for StartAnalysis.
	FindSimilar(ctx context.Context, dir string) (stop func() bool, err error)
}

// Face is one face of a photo.
type Face struct {
	Picture Picture
	Person  int    // 0 for a face of nobody, or of a hidden person
	Eyes    string // "closed" (they may be), "unsure" or ""
}

// Ranking is the order of one person's photos.
type Ranking struct {
	Person int
	Files  []string // the best first
}

// Listing is the shots of a folder.
type Listing struct {
	Photos     []Photo
	Unreadable int // files and folders that could not be read
}

// Photo is a shot as the window shows it: shoot.Photo, which this package can't
// name, because what it is read with is not for a caller's side.
type Photo struct {
	Shown                      string   // the file that stands for the shot
	Files                      []string // Shown first
	TakenAt                    string
	DateFromFile               bool // TakenAt is the file's date
	Size                       int64
	Width, Height              int
	Video                      bool
	Picked, Rejected, Exported bool
	Stars                      int
}

// Picture is a JPEG copy of a photo.
type Picture struct {
	JPEG          []byte
	Width, Height int
}

// Score is what the analysis measured of one file.
type Score struct {
	Overall float64 // 0 to 1
	Faces   int
}

// Group is the place of one file in the groups of similar shots.
type Group struct {
	Key  string // of the group: the first file stored for it, which the caller never sees
	Keep bool   // the shot is meant to stay when the others are moved
}

// Opinion is what the AI says about one file. Scores run from 0 to 1, and a
// part that is 0 was not measured.
type Opinion struct {
	Overall, Aesthetic, Composition, Sharpness, Face float64
	Faces, EyesClosed                                int
	Scene, Description                               string
	Issues                                           []string
}

// Taken is how a photo was taken, in the words of the inspector.
type Taken struct {
	Aperture, Shutter, ISO string
}

// Analyses says what can be analyzed on this computer.
type Analyses struct {
	Scores       bool `json:"scores_and_faces" sees:"-"`
	Descriptions bool `json:"descriptions" sees:"-"`
}

// Shoot is a folder that the person has opened before.
type Shoot struct {
	Path   string
	Photos int    // -1 if that was not recorded
	Date   string // of its oldest file, as RFC 3339, or empty
}
