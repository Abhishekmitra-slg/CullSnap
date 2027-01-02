package actions

import (
	"context"
	"cullsnap/internal/permission"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The tools that ask the person to take a step. None of them moves, copies or
// sends anything: the window opens the same dialog the person would, and the
// person decides there.

// maxExported is how many photos one export.request can name.
const maxExported = 500

type askParams struct {
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type exportParams struct {
	IDs    []string `json:"ids,omitempty" jsonschema:"ids of up to 500 photos; without them the picked ones"`
	Reason string   `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type paidParams struct {
	Scope  string `json:"scope,omitempty" jsonschema:"missing (without it), picked or all"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type askResult struct {
	Status  string `json:"status" sees:"-"` // "waiting" for the person
	Request string `json:"request" sees:"-"`
	Photos  int    `json:"photos,omitempty" sees:"-"` // how many it is about
}

// ask puts the step before the person.
func ask(ctx context.Context, c *Call, step Ask) (askResult, error) {
	if utf8.RuneCountInString(step.Reason) > maxReasonRunes {
		return askResult{}, Errorf(CodeInvalid, "the reason has at most %d characters", maxReasonRunes)
	}
	desk, err := deskOf(c)
	if err != nil {
		return askResult{}, err
	}
	id, err := desk.Ask(ctx, c.Folder, step)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to ask the person: %w", err)
	}
	return askResult{Status: RequestWaiting, Request: id, Photos: step.Count}, nil
}

func (r reader) askMoveRejects(ctx context.Context, c *Call, p askParams) (askResult, error) {
	listing, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
	}
	var files []string
	for i := range listing.Photos {
		if listing.Photos[i].Rejected {
			files = append(files, listing.Photos[i].Shown)
		}
	}
	if len(files) == 0 {
		return askResult{}, Errorf(CodeRefused, "no photo is rejected")
	}
	return ask(ctx, c, Ask{Kind: AskRejects, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askMoveSimilar(ctx context.Context, c *Call, p askParams) (askResult, error) {
	listing, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
	}
	groups, err := r.library.Groups(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	var files []string
	for i := range listing.Photos {
		if group, ok := groups[listing.Photos[i].Shown]; ok && !group.Keep {
			files = append(files, listing.Photos[i].Shown)
		}
	}
	if len(files) == 0 {
		return askResult{}, Errorf(CodeRefused, "there are no similar shots to move, search for them first")
	}
	return ask(ctx, c, Ask{Kind: AskSimilar, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askExport(ctx context.Context, c *Call, p exportParams) (askResult, error) {
	var files []string
	if len(p.IDs) > 0 {
		photos, err := r.named(ctx, c, p.IDs, maxExported)
		if err != nil {
			return askResult{}, err
		}
		for _, photo := range photos {
			files = append(files, photo.Shown)
		}
		slices.Sort(files)
		files = slices.Compact(files)
	} else {
		listing, err := r.library.Photos(ctx, c.Folder)
		if err != nil {
			return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
		}
		for i := range listing.Photos {
			if listing.Photos[i].Picked {
				files = append(files, listing.Photos[i].Shown)
			}
		}
		if len(files) == 0 {
			return askResult{}, Errorf(CodeRefused, "no photo is picked, name the photos to export")
		}
	}
	return ask(ctx, c, Ask{Kind: AskExport, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askPaidAnalysis(ctx context.Context, c *Call, p paidParams) (askResult, error) {
	scope := p.Scope
	if scope == "" {
		scope = "missing"
	}
	if scope != "missing" && scope != "picked" && scope != "all" {
		return askResult{}, Errorf(CodeInvalid, "scope is missing, picked or all")
	}
	ready, err := r.library.PaidAnalysisReady(ctx)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the chosen provider: %w", err)
	}
	if !ready {
		return askResult{}, Errorf(CodeRefused, "no provider is set up, analysis_start analyzes on this computer")
	}
	return ask(ctx, c, Ask{Kind: AskPaid, Scope: scope, Reason: p.Reason})
}

type keepParams struct {
	ID     string `json:"id" jsonschema:"id of the photo that should stay"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type personParams struct {
	Person string `json:"person" jsonschema:"id of the person"`
	Name   string `json:"name,omitempty" jsonschema:"their name, exactly as the person wrote it to you"`
	Hide   bool   `json:"hide,omitempty" jsonschema:"hide them instead"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type mergeParams struct {
	Person string `json:"person" jsonschema:"id of the person who is there twice"`
	Into   string `json:"into" jsonschema:"id of the one to merge them into"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type conflictRow struct {
	ID    string `json:"id" sees:"-"`
	Path  string `json:"path,omitempty" sees:"names"`
	Stars int    `json:"stars" sees:"marks"` // CullSnap's
}

type conflictsResult struct {
	Photos []conflictRow `json:"photos" sees:"-"`
	Total  int           `json:"total" sees:"-"`
}

// RowCount implements Rows.
func (r conflictsResult) RowCount() int { return len(r.Photos) }

// FirstRows implements Rows.
func (r conflictsResult) FirstRows(n int) any { r.Photos = r.Photos[:n]; return r }

// conflicted returns the photos whose stars differ from their file.
func (r reader) conflicted(ctx context.Context, c *Call) ([]*Photo, error) {
	files, err := r.library.RatingConflicts(ctx, c.Folder)
	if err != nil {
		return nil, fmt.Errorf("failed to read the rating conflicts: %w", err)
	}
	listing, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return nil, fmt.Errorf("failed to list the photos: %w", err)
	}
	var photos []*Photo
	for i := range listing.Photos {
		if slices.ContainsFunc(listing.Photos[i].Files, func(file string) bool { return slices.Contains(files, file) }) {
			photos = append(photos, &listing.Photos[i])
		}
	}
	return photos, nil
}

func (r reader) ratingConflicts(ctx context.Context, c *Call, _ noParams) (conflictsResult, error) {
	photos, err := r.conflicted(ctx, c)
	if err != nil {
		return conflictsResult{}, err
	}
	result := conflictsResult{Photos: make([]conflictRow, len(photos)), Total: len(photos)}
	for i, photo := range photos {
		result.Photos[i] = conflictRow{ID: c.IDs.Photo(photo.Shown), Path: c.path(photo.Shown), Stars: photo.Stars}
	}
	return result, nil
}

func (r reader) askRatings(ctx context.Context, c *Call, p askParams) (askResult, error) {
	photos, err := r.conflicted(ctx, c)
	if err != nil {
		return askResult{}, err
	}
	if len(photos) == 0 {
		return askResult{}, Errorf(CodeRefused, "no stars differ")
	}
	return ask(ctx, c, Ask{Kind: AskRatings, Count: len(photos), Reason: p.Reason})
}

func (r reader) askKeep(ctx context.Context, c *Call, p keepParams) (askResult, error) {
	photos, err := r.named(ctx, c, []string{p.ID}, 1)
	if err != nil {
		return askResult{}, err
	}
	groups, err := r.library.Groups(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	group, ok := groups[photos[0].Shown]
	if !ok {
		return askResult{}, Errorf(CodeRefused, "%s is in no group of similar shots", p.ID)
	}
	if group.Keep {
		return askResult{}, Errorf(CodeRefused, "%s stays already", p.ID)
	}
	return ask(ctx, c, Ask{Kind: AskKeep, Files: []string{photos[0].Shown}, Count: 1, Reason: p.Reason})
}

// person returns the number of a person of the folder who is not hidden.
func (r reader) person(ctx context.Context, c *Call, id string) (int, error) {
	number, err := c.IDs.PersonCluster(id)
	if err != nil {
		return 0, err
	}
	people, err := r.library.People(ctx, c.Folder)
	if err != nil {
		return 0, fmt.Errorf("failed to read the people: %w", err)
	}
	for _, on := range people {
		if slices.Contains(on, number) {
			return number, nil
		}
	}
	return 0, Errorf(CodeUnknownID, "%s is not among the people any more", id)
}

// maxNameRunes is the longest name that can be asked for.
const maxNameRunes = 100

func (r reader) askPerson(ctx context.Context, c *Call, p personParams) (askResult, error) {
	if !c.Allows(permission.Faces) {
		return askResult{}, switchedOff()
	}
	name := strings.TrimSpace(p.Name)
	if (name == "") != p.Hide {
		return askResult{}, Errorf(CodeInvalid, "give a name, or hide")
	}
	number, err := r.person(ctx, c, p.Person)
	if err != nil {
		return askResult{}, err
	}
	step := Ask{Kind: AskHide, People: []int{number}, Reason: p.Reason}
	if !p.Hide {
		quoter, ok := c.Scope.(Quoter)
		if !ok || utf8.RuneCountInString(name) > maxNameRunes || !quoter.Quoted(name) {
			return askResult{}, Errorf(CodeRefused, "a name has to be one that the person wrote to you in this conversation")
		}
		step.Kind, step.Name = AskName, name
	}
	return ask(ctx, c, step)
}

func (r reader) askMerge(ctx context.Context, c *Call, p mergeParams) (askResult, error) {
	if !c.Allows(permission.Faces) {
		return askResult{}, switchedOff()
	}
	var numbers []int
	for _, id := range []string{p.Person, p.Into} {
		number, err := r.person(ctx, c, id)
		if err != nil {
			return askResult{}, err
		}
		numbers = append(numbers, number)
	}
	if numbers[0] == numbers[1] {
		return askResult{}, Errorf(CodeInvalid, "name two different people")
	}
	return ask(ctx, c, Ask{Kind: AskMerge, People: numbers, Reason: p.Reason})
}
