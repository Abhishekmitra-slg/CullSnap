package actions

import (
	"cmp"
	"context"
	"cullsnap/internal/permission"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The tools that put something before the person: marks, the offer to show
// photos, and what became of both. None of them changes what the window shows.

const (
	maxMarks       = 500 // photos of one marks_set call
	maxShown       = 500 // photos of one window_show call
	maxReasonRunes = 200 // of one mark's reason

	// requestWait is how long requests_status waits for the person. Agents give
	// up on a tool call after a time that differs between them.
	requestWait = 20 * time.Second
)

type markParams struct {
	Photos []markParam `json:"photos" jsonschema:"1 to 500 photos with the marks to give them"`
}

type markParam struct {
	ID     string `json:"id" jsonschema:"id of the photo; a connected program may give its path instead"`
	Flag   string `json:"flag,omitempty" jsonschema:"picked, rejected, or none to take the flag away; without it the flag stays"`
	Stars  *int   `json:"stars,omitempty" jsonschema:"0 to 5 stars; without it the stars stay"`
	Reason string `json:"reason" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type markResult struct {
	Suggested int `json:"waiting_for_the_person" sees:"marks"`
	Applied   int `json:"marked" sees:"marks"`
	Unchanged int `json:"already_so" sees:"marks"`
}

type undoParams struct {
	IDs []string `json:"ids,omitempty" jsonschema:"ids of up to 500 photos; a connected program may give their paths instead; without any, everything that this program marked by itself in the folder"`
}

type undoResult struct {
	Files int `json:"files_taken_back" sees:"marks"`
}

type suggestionsParams struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"rows to answer with, 1 to 100, 50 without"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the answer before"`
}

type suggestionRow struct {
	ID    string `json:"id" sees:"-"`
	Path  string `json:"path,omitempty" sees:"names"`
	Flag  string `json:"flag,omitempty" sees:"marks"`
	Stars *int   `json:"stars,omitempty" sees:"marks"`
	State string `json:"state" sees:"marks"`
}

type suggestionsResult struct {
	Rows  []suggestionRow `json:"suggestions" sees:"-"`
	Total int             `json:"total" sees:"-"`
	Next  string          `json:"next_cursor,omitempty" sees:"-"`
	start int
}

// RowCount implements Rows.
func (r suggestionsResult) RowCount() int { return len(r.Rows) }

// FirstRows implements Rows.
func (r suggestionsResult) FirstRows(n int) any {
	r.Rows = r.Rows[:n]
	r.Next = strconv.Itoa(r.start + n)
	return r
}

type showParams struct {
	IDs []string `json:"ids" jsonschema:"ids of 1 to 500 photos; a connected program may give their paths instead"`
}

type showResult struct {
	Offered int `json:"offered" sees:"-"` // photos behind the line the person can click
}

type requestParams struct {
	Request string `json:"request" jsonschema:"id of the request, as the tool that made it answered"`
}

type requestResult struct {
	Request string `json:"request" sees:"-"`
	Status  string `json:"status" sees:"-"`
	Outcome string `json:"outcome,omitempty" sees:"-"`
}

// deskOf returns the caller's desk.
func deskOf(c *Call) (Desk, error) {
	desk, ok := c.Scope.(Desk)
	if !ok {
		return nil, Errorf(CodeRefused, "nothing can be put before the person for this program")
	}
	return desk, nil
}

// wanted checks one mark of a call and puts it in the words of a desk.
func (p *markParam) wanted() (NewMark, error) {
	mark := NewMark{Flag: p.Flag, Stars: p.Stars, Reason: strings.TrimSpace(clean(p.Reason, maxReasonRunes, false))}
	switch {
	case p.Flag != "" && p.Flag != FlagPicked && p.Flag != FlagRejected && p.Flag != FlagNone:
		return mark, Errorf(CodeInvalid, "flag of %s is picked, rejected or none", truncate(p.ID, maxName))
	case p.Stars != nil && (*p.Stars < 0 || *p.Stars > 5):
		return mark, Errorf(CodeInvalid, "stars of %s are 0 to 5", truncate(p.ID, maxName))
	case p.Flag == "" && p.Stars == nil:
		return mark, Errorf(CodeInvalid, "%s has neither a flag nor stars", truncate(p.ID, maxName))
	case mark.Reason == "":
		return mark, Errorf(CodeInvalid, "%s has no reason", truncate(p.ID, maxName))
	}
	return mark, nil
}

func (r reader) mark(ctx context.Context, c *Call, p markParams) (markResult, error) {
	desk, err := deskOf(c)
	if err != nil {
		return markResult{}, err
	}
	if len(p.Photos) == 0 || len(p.Photos) > maxMarks {
		return markResult{}, Errorf(CodeInvalid, "name 1 to %d photos", maxMarks)
	}
	ids := make([]string, len(p.Photos))
	for i := range p.Photos {
		ids[i] = p.Photos[i].ID
	}
	photos, err := r.named(ctx, c, ids, maxMarks)
	if err != nil {
		return markResult{}, err
	}
	// Every mark is checked before the first is put down. Of a photo named twice
	// the later mark counts.
	marks := make([]NewMark, 0, len(photos))
	at := make(map[string]int, len(photos))
	for i, photo := range photos {
		mark, err := p.Photos[i].wanted()
		if err != nil {
			return markResult{}, err
		}
		mark.Files = photo.Files
		if earlier, named := at[photo.Shown]; named {
			marks[earlier] = mark
			continue
		}
		at[photo.Shown] = len(marks)
		marks = append(marks, mark)
	}
	marked, err := desk.Mark(ctx, c.Folder, c.Decision.Verdict == permission.Run, marks)
	if err != nil {
		return markResult{}, fmt.Errorf("failed to suggest the marks: %w", err)
	}
	return markResult(marked), nil
}

// unmark takes back the caller's own direct marks.
func (r reader) unmark(ctx context.Context, c *Call, p undoParams) (undoResult, error) {
	desk, err := deskOf(c)
	if err != nil {
		return undoResult{}, err
	}
	var files []string
	if len(p.IDs) > 0 {
		photos, err := r.named(ctx, c, p.IDs, maxMarks)
		if err != nil {
			return undoResult{}, err
		}
		for _, photo := range photos {
			files = append(files, photo.Files...)
		}
	}
	taken, err := desk.TakeBack(ctx, c.Folder, files)
	if err != nil {
		return undoResult{}, fmt.Errorf("failed to take back the marks: %w", err)
	}
	return undoResult{Files: taken}, nil
}

// suggestions lists what the caller suggested, a shot once for each suggestion
// of it. Files that have left the folder are left out.
func (r reader) suggestions(ctx context.Context, c *Call, p suggestionsParams) (suggestionsResult, error) {
	desk, err := deskOf(c)
	if err != nil {
		return suggestionsResult{}, err
	}
	if p.Limit < 0 || p.Limit > maxPageRows {
		return suggestionsResult{}, Errorf(CodeInvalid, "limit is 1 to %d", maxPageRows)
	}
	start, err := cursorStart(p.Cursor)
	if err != nil {
		return suggestionsResult{}, err
	}
	all, err := desk.Suggestions(ctx, c.Folder)
	if err != nil {
		return suggestionsResult{}, fmt.Errorf("failed to read the suggestions: %w", err)
	}
	folder, err := r.index(ctx, c)
	if err != nil {
		return suggestionsResult{}, err
	}
	shown := map[string]string{} // by file
	for i := range folder.Photos {
		for _, file := range folder.Photos[i].Files {
			shown[file] = folder.Photos[i].Shown
		}
	}

	type key struct {
		shot, flag, state string
		stars             int
	}
	seen := map[key]bool{}
	var found []Suggestion
	for _, s := range all {
		shot, ok := shown[s.File]
		if !ok {
			continue
		}
		k := key{shot: shot, flag: s.Flag, state: s.State, stars: -1}
		if s.Stars != nil {
			k.stars = *s.Stars
		}
		// The two files of a pair carry the same suggestion.
		if !seen[k] {
			seen[k] = true
			s.File = shot
			found = append(found, s)
		}
	}

	result := suggestionsResult{Rows: []suggestionRow{}, Total: len(found), start: start}
	if start >= len(found) {
		return result, nil
	}
	end := min(start+cmp.Or(p.Limit, pageRows), len(found))
	for _, s := range found[start:end] {
		result.Rows = append(result.Rows, suggestionRow{ID: c.IDs.Photo(s.File), Path: c.path(s.File), Flag: s.Flag, Stars: s.Stars, State: s.State})
	}
	if end < len(found) {
		result.Next = strconv.Itoa(end)
	}
	return result, nil
}

func (r reader) show(ctx context.Context, c *Call, p showParams) (showResult, error) {
	desk, err := deskOf(c)
	if err != nil {
		return showResult{}, err
	}
	photos, err := r.named(ctx, c, p.IDs, maxShown)
	if err != nil {
		return showResult{}, err
	}
	var files []string
	seen := map[string]bool{}
	for _, photo := range photos {
		if !seen[photo.Shown] {
			seen[photo.Shown] = true
			files = append(files, photo.Shown)
		}
	}
	if err := desk.Offer(ctx, c.Folder, files); err != nil {
		return showResult{}, fmt.Errorf("failed to offer the photos: %w", err)
	}
	return showResult{Offered: len(files)}, nil
}

// requestStatus waits for the person's answer. Only one call of a caller waits
// at a time: a caller runs few calls at once, and waiting ones would block the
// others. A further one is answered with the request as it is.
func (r reader) requestStatus(ctx context.Context, c *Call, p requestParams) (requestResult, error) {
	desk, err := deskOf(c)
	if err != nil {
		return requestResult{}, err
	}
	var wait time.Duration
	if _, busy := r.waiting.LoadOrStore(c.Caller.ID, true); !busy {
		defer r.waiting.Delete(c.Caller.ID)
		wait = requestWait
	}
	request, err := desk.Request(ctx, p.Request, wait)
	if err != nil {
		return requestResult{}, fmt.Errorf("failed to read a request: %w", err)
	}
	return requestResult{Request: p.Request, Status: request.State, Outcome: request.Outcome}, nil
}
