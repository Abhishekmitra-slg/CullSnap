// Package review keeps what an assistant or a connected program puts before the
// person: suggested marks, the offer to show photos, and requests. Nothing here
// marks or moves anything. A mark is made when the person applies a suggestion,
// through the same change as their own keys.
package review

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/logger"
	"cullsnap/internal/suggest"
	"cullsnap/internal/trace"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

// The flags as they are stored.
const (
	flagPick   = "pick"
	flagReject = "reject"
	flagNone   = "none"
)

// MarksPerTurn and maxPerDay are the limits of suggestions, counted in files, so that both files of a RAW and
// JPEG pair count. They are not settings.
const (
	MarksPerTurn = 5_000
	maxPerDay    = 50_000
)

// Store is what the service needs of the database.
type Store interface {
	AddSuggestions(by trace.By, folder string, marks []suggest.Mark, limits suggest.Limits) (waiting, unchanged int, err error)
	SuggestAndMark(by trace.By, folder string, marks []suggest.Mark, limits suggest.Limits) (suggest.Stored, error)
	TakeBackMarks(by trace.By, runs []int64, paths []string) ([]suggest.Change, error)
	SuggestionsOfRun(run int64) ([]suggest.Suggestion, error)
	SuggestionsOfMaker(kind trace.Kind, ref, dir string) ([]suggest.Suggestion, error)
	OpenSuggestionRuns(dir string) ([]int64, error)
	RunName(run int64) (string, error)
	RunFolder(run int64) (string, error)
	SettleSuggestions(run int64) error
	DismissSuggestions(by trace.By, run int64) error
	ChooseSuggestions(run int64, paths []string, choice string) error
	Person() (trace.By, error)
}

// Turn is the work of a caller at this moment. It is asked right before
// something is written, because the turn can have ended and the person can have
// opened another folder while a call was on its way.
type Turn interface {
	// Now returns who acts, and on which folder, for the call of ctx. It fails
	// where that call may not write anything any more, such as one of a turn
	// that is over while another runs.
	Now(ctx context.Context) (Acting, error)
}

// Acting says who acts now.
type Acting struct {
	By     trace.By
	Kind   trace.Kind // assistant or connection
	Ref    string     // the id of the assistant or program
	Folder string
	// PerRun is how many files may wait under one run, MarksPerTurn if 0: a run
	// of a connected program is an hour and not one turn.
	PerRun int
	// Direct says that the person lets this caller mark, by itself, a photo that
	// has no mark. It is read here, right before writing, and not only by the gate.
	Direct bool
}

// Window is what the desk tells the window.
type Window interface {
	// ShownFolder returns the folder the window shows, or "".
	ShownFolder() string
	// Offered shows a line that shows these files when clicked. A later offer of
	// the same run takes the place of the earlier one.
	Offered(run int64, folder string, files []string)
	// Suggested says that the suggestions of a run have changed.
	Suggested(run int64)
	// Asked says that a new request waits for the person.
	Asked(id string, run int64)
	// Marked says that marks of a run were set at once, or taken back again.
	Marked(run int64, folder string, changes []suggest.Change)
}

// Service keeps suggestions and requests.
type Service struct {
	store    Store
	window   Window
	requests *Requests
}

// New returns the service.
func New(store Store, window Window) *Service {
	return &Service{store: store, window: window, requests: NewRequests()}
}

// Requests returns the requests of all callers.
func (s *Service) Requests() *Requests { return s.requests }

// Desk returns the desk of one caller. caller is the id its requests are under.
func (s *Service) Desk(caller string, turn Turn) *Desk {
	return &Desk{service: s, caller: caller, turn: turn}
}

// Desk is where one caller puts things before the person.
type Desk struct {
	service *Service
	caller  string
	turn    Turn
}

var _ actions.Desk = (*Desk)(nil)

// acting returns the turn, if it still works on folder.
func (d *Desk) acting(ctx context.Context, folder string) (Acting, error) {
	now, err := d.turn.Now(ctx)
	if err != nil {
		return Acting{}, err
	}
	if now.Folder != folder {
		return Acting{}, actions.Errorf(actions.CodeRefused, "another folder is open now")
	}
	return now, nil
}

// The database's words for a flag, by the words of the actions.
var flagOf = map[string]string{
	"":                   "",
	actions.FlagPicked:   flagPick,
	actions.FlagRejected: flagReject,
	actions.FlagNone:     flagNone,
}

var flagName = map[string]string{
	flagPick:   actions.FlagPicked,
	flagReject: actions.FlagRejected,
	flagNone:   actions.FlagNone,
}

// Mark implements actions.Desk. A photo without a mark is marked at once where
// the gate and the caller's own setting both say so; everything else waits.
func (d *Desk) Mark(ctx context.Context, folder string, direct bool, marks []actions.NewMark) (actions.Marked, error) {
	var files []suggest.Mark
	for i := range marks {
		mark := &marks[i]
		flag, known := flagOf[mark.Flag]
		if !known {
			return actions.Marked{}, actions.Errorf(actions.CodeInvalid, "flag is picked, rejected or none")
		}
		stars := -1
		if mark.Stars != nil {
			stars = *mark.Stars
		}
		for _, path := range mark.Files {
			if err := ctx.Err(); err != nil {
				return actions.Marked{}, fmt.Errorf("failed to suggest marks: %w", err)
			}
			info, err := os.Stat(path)
			if err != nil {
				logger.Log.Debug("review: a file to mark cannot be read", "path", path, "error", err)
				return actions.Marked{}, actions.Errorf(actions.CodeInvalid, "a photo is not there any more, list the folder again")
			}
			files = append(files, suggest.Mark{
				Path: path, Flag: flag, Stars: stars, Reason: mark.Reason, Shot: i,
				Size: info.Size(), Modified: info.ModTime().UnixNano(),
			})
		}
	}
	// Asked after the files were read, which can take long on a slow drive.
	now, err := d.acting(ctx, folder)
	if err != nil {
		return actions.Marked{}, err
	}
	limits := suggest.Limits{PerRun: cmp.Or(now.PerRun, MarksPerTurn), PerDay: maxPerDay}
	var stored suggest.Stored
	// The person let it mark while they looked at this folder: with another one
	// on screen it only suggests.
	if direct && now.Direct && d.service.window.ShownFolder() == folder {
		stored, err = d.service.store.SuggestAndMark(now.By, folder, files, limits)
	} else {
		stored.Waiting, stored.Unchanged, err = d.service.store.AddSuggestions(now.By, folder, files, limits)
	}
	if errors.Is(err, suggest.ErrRunOver) {
		return actions.Marked{}, actions.Errorf(actions.CodeRefused, "this turn is over")
	}
	// A refusal and no limit: offering to go on would only fail again.
	if errors.Is(err, suggest.ErrTooManyToday) {
		return actions.Marked{}, actions.Errorf(actions.CodeRefused, "the limit of suggestions for today is reached, tell the person")
	}
	if errors.Is(err, suggest.ErrTooMany) {
		return actions.Marked{}, actions.Errorf(actions.CodeLimit, "the limit of suggestions is reached, tell the person")
	}
	if err != nil {
		return actions.Marked{}, fmt.Errorf("failed to suggest marks: %w", err)
	}
	if len(stored.Changes) > 0 {
		d.service.window.Marked(now.By.Run(), folder, stored.Changes)
	}
	d.service.window.Suggested(now.By.Run())
	return actions.Marked{Suggested: stored.Waiting, Applied: stored.Marked, Unchanged: stored.Unchanged}, nil
}

// TakeBack implements actions.Desk: the caller takes back what it marked by
// itself about the folder, where nobody has changed it since.
func (d *Desk) TakeBack(ctx context.Context, folder string, files []string) (int, error) {
	now, err := d.acting(ctx, folder)
	if err != nil {
		return 0, err
	}
	rows, err := d.service.store.SuggestionsOfMaker(now.Kind, now.Ref, folder)
	if err != nil {
		return 0, fmt.Errorf("failed to read what was marked: %w", err)
	}
	var runs []int64
	for i := range rows {
		if rows[i].State == suggest.Marked && !slices.Contains(runs, rows[i].Run) {
			runs = append(runs, rows[i].Run)
		}
	}
	if len(runs) == 0 {
		return 0, nil
	}
	changes, err := d.service.store.TakeBackMarks(now.By, runs, files)
	if err != nil {
		return 0, fmt.Errorf("failed to take back marks: %w", err)
	}
	if len(changes) > 0 {
		d.service.window.Marked(now.By.Run(), folder, changes)
	}
	for _, run := range runs {
		d.service.window.Suggested(run)
	}
	return len(changes), nil
}

// TakeBackRun is the person taking back what one run marked by itself.
func (s *Service) TakeBackRun(run int64) ([]suggest.Change, error) {
	by, err := s.store.Person()
	if err != nil {
		return nil, err
	}
	changes, err := s.store.TakeBackMarks(by, []int64{run}, nil)
	if err != nil {
		return nil, err
	}
	s.window.Suggested(run)
	return changes, nil
}

// Suggestions implements actions.Desk.
func (d *Desk) Suggestions(ctx context.Context, folder string) ([]actions.Suggestion, error) {
	now, err := d.acting(ctx, folder)
	if err != nil {
		return nil, err
	}
	rows, err := d.service.store.SuggestionsOfMaker(now.Kind, now.Ref, folder)
	if err != nil {
		return nil, fmt.Errorf("failed to read suggestions: %w", err)
	}
	found := make([]actions.Suggestion, 0, len(rows))
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("failed to read suggestions: %w", err)
		}
		row := &rows[i]
		state := row.State
		if state == suggest.Open {
			if status := statusOf(row); status == StatusGone || status == StatusChanged {
				state = actions.SuggestionOutdated
			}
		}
		suggestion := actions.Suggestion{File: row.Path, State: state}
		if row.SetFlag {
			suggestion.Flag = flagName[row.FlagTo]
		}
		if row.SetStars {
			suggestion.Stars = &row.StarsTo
		}
		found = append(found, suggestion)
	}
	return found, nil
}

// Offer implements actions.Desk.
func (d *Desk) Offer(ctx context.Context, folder string, files []string) error {
	now, err := d.acting(ctx, folder)
	if err != nil {
		return err
	}
	if d.service.window.ShownFolder() != folder {
		return actions.Errorf(actions.CodeRefused, "the window does not show this folder")
	}
	d.service.window.Offered(now.By.Run(), folder, files)
	return nil
}

// Request implements actions.Desk.
func (d *Desk) Request(ctx context.Context, id string, wait time.Duration) (actions.Request, error) {
	return d.service.requests.Wait(ctx, d.caller, id, wait)
}

// Ask implements actions.Desk.
func (d *Desk) Ask(ctx context.Context, folder string, ask actions.Ask) (string, error) {
	now, err := d.acting(ctx, folder)
	if err != nil {
		return "", err
	}
	id, err := d.service.requests.Add(NewRequest{
		Caller: d.caller, Outside: now.Kind == trace.KindConnection, Turn: now.By.Run(),
		Detail: Detail{Kind: ask.Kind, Folder: folder, Files: ask.Files, Count: ask.Count, Scope: ask.Scope, Reason: ask.Reason, People: ask.People, Name: ask.Name, Value: ask.Value},
	})
	if err != nil {
		return "", err
	}
	d.service.window.Asked(id, now.By.Run())
	return id, nil
}
