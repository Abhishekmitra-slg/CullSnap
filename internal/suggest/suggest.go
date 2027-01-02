// Package suggest holds what is stored about one suggestion of an assistant or a
// connected program. It is apart from the database so that the code that puts
// suggestions before the person needs no part of it: the database package also
// holds what providers have cost, which that code must not reach.
package suggest

import (
	"errors"
	"fmt"
)

// What became of a suggestion.
const (
	Open      = "open"
	Applied   = "applied"
	Dismissed = "dismissed"
	Replaced  = "replaced" // the same maker suggested something newer
	// Marked and TakenBack are of marks the caller set itself, which the person
	// lets an assistant do for photos that had no mark.
	Marked    = "marked"
	TakenBack = "taken_back"
)

// What the person has chosen for a suggestion in the review, before applying.
const (
	ChoiceNone     = ""
	ChoiceAccepted = "accepted"
	ChoiceLeftOut  = "left_out"
)

// ErrTooMany refuses suggestions beyond a limit. Nothing of the call was stored
// then.
var ErrTooMany = errors.New("the limit of suggestions is reached")

// ErrTooManyToday is ErrTooMany for the limit of a day, which going on does not
// lift.
var ErrTooManyToday = fmt.Errorf("%w for today", ErrTooMany)

// ErrRunOver refuses suggestions of a run that may not add any more.
var ErrRunOver = errors.New("this turn is over")

// Mark is what is suggested for one file.
type Mark struct {
	Path string
	// Flag is "pick", "reject" or "none", and empty to leave the flag. Stars
	// below 0 leave the stars.
	Flag  string
	Stars int
	// Size and Modified tell later whether the file is still the one looked at.
	Size, Modified int64
	Reason         string
	// Shot numbers the photo that the file belongs to within one call.
	Shot int
}

// Change is a mark that was written without the person applying it: set by an
// assistant itself, or taken back again.
type Change struct {
	Path      string `json:"path"`
	SetFlag   bool   `json:"setFlag"`
	FlagFrom  string `json:"flagFrom"`
	FlagTo    string `json:"flagTo"`
	SetStars  bool   `json:"setStars"`
	StarsFrom int    `json:"starsFrom"`
	StarsTo   int    `json:"starsTo"`
}

// Stored says what became of the shots of one call.
type Stored struct {
	Waiting, Unchanged, Marked int
	Changes                    []Change // what was marked at once
}

// Limits bounds how much may be suggested.
type Limits struct {
	PerRun int // files waiting of one run
	PerDay int // files stored for one maker since midnight, taken back ones too
}

// Suggestion is one stored row, with the marks the file has now.
type Suggestion struct {
	Run                int64
	Path               string
	SetFlag, SetStars  bool
	FlagFrom, FlagTo   string
	StarsFrom, StarsTo int
	Size, Modified     int64
	Reason             string
	Choice, State      string

	// Flag and Stars are what the file is marked with now. FlagOwn and StarsOwn
	// say that an assistant or program set that mark by itself, so that a newer
	// suggestion may replace it without asking about the person's work.
	Flag              string
	Stars             int
	FlagOwn, StarsOwn bool
}
