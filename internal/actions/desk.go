package actions

import (
	"context"
	"cullsnap/internal/permission"
	"time"
)

// Desk is where a caller's suggestions, offers and requests wait for the person.
// The Scope of a caller that has one implements it; without it the tools that
// need it are refused.
//
// Files are full paths, of the caller's own folder. Nothing it answers with is
// text of the caller's or names a file, a folder or a person, except
// Suggestion.File, which never leaves as it is. That holds for its errors and a
// request's outcome too.
//
// Listing a large folder lies between the gate and the desk, so a desk checks
// again, in the step that writes, that the turn still runs, that the folder is
// still the caller's and, before it marks at once, that the person still allows
// it. Offer refuses a folder that the window does not show, and a caller has one
// open offer a turn, which a later one replaces.
type Desk interface {
	// Mark puts marks before the person as suggestions of this caller. With
	// direct, the person lets the caller mark by itself, and a photo that has no
	// mark may be marked at once. A desk that can't do that suggests, and says so
	// in what it answers. It refuses a call as a whole, with an *Error, for
	// instance at a limit: nothing is done and left unrecorded.
	Mark(ctx context.Context, folder string, direct bool, marks []NewMark) (Marked, error)
	// Suggestions returns what this caller has suggested for the folder, the
	// newest first, and what became of it.
	Suggestions(ctx context.Context, folder string) ([]Suggestion, error)
	// TakeBack takes away the marks that this caller set by itself on these
	// files, or on all of the folder without files, where nobody has changed them
	// since. It returns how many files it changed.
	TakeBack(ctx context.Context, folder string, files []string) (int, error)
	// Offer shows the person a line that shows these files when clicked. It never
	// changes what the window shows by itself: the next key press would mark a
	// photo the person did not mean.
	Offer(ctx context.Context, folder string, files []string) error
	// Request returns a request of this caller. While it is open, it waits for
	// the answer up to wait, and returns early when ctx ends. An id it does not
	// know is an *Error.
	Request(ctx context.Context, id string, wait time.Duration) (Request, error)
	// Ask puts a step before the person and returns the id of the request.
	// Nothing happens unless the person takes the step.
	Ask(ctx context.Context, folder string, ask Ask) (id string, err error)
}

// The kinds of step a caller can ask for.
const (
	AskRejects = "rejects" // move the rejected photos aside
	AskSimilar = "similar" // move the similar shots that are not kept
	AskExport  = "export"
	AskPaid    = "paid_analysis"
	AskKeep    = "keep"    // let another shot of a group of similar ones stay
	AskRatings = "ratings" // settle the stars that differ from the files
	AskName    = "name"
	AskHide    = "hide"
	AskMerge   = "merge" // say that two people are the same
	AskOpen    = "open"  // show another recent folder
	AskImport  = "import"
	AskCloud   = "cloud"
	AskSetting = "setting"
	AskInstall = "install" // open where the local models are installed
	AskShow    = "show"    // open a section of Settings
)

// Ask is a step that a caller asks the person to take.
type Ask struct {
	Kind   string
	Files  []string // what it is about, if it is about files
	Count  int      // the photos it is about, 0 if that is not known
	Scope  string   // of a paid analysis
	Reason string   // in the caller's words
	People []int    // the numbers of the people it is about
	Name   string   // of a person, as the person wrote it; or of a setting or section
	Value  string   // what a setting should become
}

// Quoter is the Scope of a caller that the person writes to. Quoted reports
// whether text stands in one of the person's own messages: a name for someone
// may only come from there, as a photo could carry one to be planted.
type Quoter interface {
	Quoted(text string) bool
}

// The flags of a suggested mark.
const (
	FlagPicked   = "picked"
	FlagRejected = "rejected"
	FlagNone     = "none" // takes the flag away
)

// NewMark is a mark a caller suggests for one shot.
type NewMark struct {
	Files  []string // every file of the shot, as the database keeps marks per file
	Flag   string   // FlagPicked, FlagRejected, FlagNone or empty to leave it
	Stars  *int     // 0 to 5, or nil to leave them
	Reason string   // the caller's words, cut and cleaned
}

// Marked counts the shots of one Mark call.
type Marked struct {
	Suggested int // they wait for the person
	Applied   int // marked at once
	Unchanged int // they are marked so already
}

// The states of a suggestion.
const (
	SuggestionOpen      = "open"
	SuggestionApplied   = "applied"
	SuggestionDismissed = "dismissed"
	SuggestionReplaced  = "replaced" // the caller suggested something newer
	SuggestionOutdated  = "outdated" // the photo or its marks changed since
)

// Suggestion is one file of what was suggested.
type Suggestion struct {
	File  string
	Flag  string
	Stars *int
	State string
}

// The states of a request.
const (
	RequestWaiting  = "waiting"
	RequestDone     = "done"
	RequestDeclined = "declined"
	RequestExpired  = "expired"
	RequestRunning  = "running" // the person agreed and the work is not over
	RequestFailed   = "failed"
	RequestClosed   = "closed" // its folder or conversation was closed
)

// Request is a step the caller has asked the person to take.
type Request struct {
	State   string
	Outcome string // CullSnap's own words, such as "moved 41 of 43"; empty while it is open
}

// askGroups says which permission each kind of request falls under.
var askGroups = map[string]permission.Group{
	AskRejects: permission.Move, AskSimilar: permission.Move, AskExport: permission.Export,
	AskPaid: permission.Paid, AskKeep: permission.Marks, AskRatings: permission.Marks,
	AskName: permission.People, AskHide: permission.People, AskMerge: permission.People,
	AskOpen: permission.Open, AskImport: permission.Bring, AskCloud: permission.Bring,
	AskSetting: permission.Settings, AskInstall: permission.Settings, AskShow: permission.Settings,
}

// AskUnder reports whether a request of this kind can be made only while group
// is on. Naming and merging people also need their faces to be seen, which
// photos that are switched off take with them.
func AskUnder(kind string, group permission.Group) bool {
	return askGroups[kind] == group ||
		(group == permission.Faces || group == permission.Photos) && askGroups[kind] == permission.People
}
