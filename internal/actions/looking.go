package actions

import (
	"cmp"
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
)

// The tools that read about faces, similar shots and rankings.

const (
	maxFaces     = 8  // of one faces_view call, the largest first
	groupRows    = 20 // of similar_list and rankings_list without a limit
	maxGroupRows = 50
)

type faceParams struct {
	ID string `json:"id" jsonschema:"id of the photo; a connected program may give its path instead"`
}

type faceRow struct {
	Person string `json:"person,omitempty" sees:"people"`
	Eyes   string `json:"eyes,omitempty" sees:"ai"` // "closed" (they may be) or "unsure"
	Width  int    `json:"width" sees:"faces"`
	Height int    `json:"height" sees:"faces"`
}

type facesResult struct {
	ID     string    `json:"id" sees:"-"`
	Path   string    `json:"path,omitempty" sees:"names"`
	Faces  []faceRow `json:"faces" sees:"-"` // in the order of the pictures
	Total  int       `json:"total" sees:"ai"`
	images []Image
}

// Pictures implements Pictured.
func (r facesResult) Pictures() []Image { return r.images }

type personRow struct {
	ID     string `json:"id" sees:"people"`
	Photos int    `json:"photos" sees:"people"`
}

type peopleResult struct {
	People []personRow `json:"people" sees:"-"`
}

type pageParams struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"rows to answer with, 1 to 50, 20 without"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the answer before"`
}

type groupPhoto struct {
	ID   string `json:"id" sees:"-"`
	Path string `json:"path,omitempty" sees:"names"`
	Keep bool   `json:"stays,omitempty" sees:"ai"`
}

type groupRow struct {
	Group  string       `json:"group" sees:"ai"`
	Photos []groupPhoto `json:"photos" sees:"-"`
}

type similarResult struct {
	Groups []groupRow `json:"groups" sees:"-"`
	Total  int        `json:"total" sees:"-"`
	Next   string     `json:"next_cursor,omitempty" sees:"-"`
	start  int
}

// RowCount implements Rows.
func (r similarResult) RowCount() int { return len(r.Groups) }

// FirstRows implements Rows.
func (r similarResult) FirstRows(n int) any {
	r.Groups = r.Groups[:n]
	r.Next = strconv.Itoa(r.start + n)
	return r
}

type rankedPhoto struct {
	ID   string `json:"id" sees:"-"`
	Path string `json:"path,omitempty" sees:"names"`
}

type rankingRow struct {
	Person string        `json:"person" sees:"people"`
	Photos []rankedPhoto `json:"best_first" sees:"ai"`
}

type rankingsResult struct {
	Rankings []rankingRow `json:"rankings" sees:"-"`
	Total    int          `json:"total" sees:"-"`
	Next     string       `json:"next_cursor,omitempty" sees:"-"`
	start    int
}

// RowCount implements Rows.
func (r rankingsResult) RowCount() int { return len(r.Rankings) }

// FirstRows implements Rows.
func (r rankingsResult) FirstRows(n int) any {
	r.Rankings = r.Rankings[:n]
	r.Next = strconv.Itoa(r.start + n)
	return r
}

// window checks the parameters of a paged list and returns the rows to answer
// with, of total.
func (p pageParams) window(total int) (start, end int, err error) {
	if p.Limit < 0 || p.Limit > maxGroupRows {
		return 0, 0, Errorf(CodeInvalid, "limit is 1 to %d", maxGroupRows)
	}
	if start, err = cursorStart(p.Cursor); err != nil {
		return 0, 0, err
	}
	start = min(start, total)
	return start, min(start+cmp.Or(p.Limit, groupRows), total), nil
}

func (r reader) faces(ctx context.Context, c *Call, p faceParams) (facesResult, error) {
	photos, err := r.named(ctx, c, []string{p.ID}, 1)
	if err != nil {
		return facesResult{}, err
	}
	photo := photos[0]
	var faces []Face
	var total int
	// A RAW and its JPEG share their faces, which are stored with one of them.
	for _, file := range photo.Files {
		if faces, total, err = r.library.Faces(ctx, c.Folder, file); err != nil {
			if ctx.Err() != nil {
				return facesResult{}, ctx.Err()
			}
			// The error can name the file, so it goes to the log and not to the caller.
			logger.Log.Warn("tool: no faces of a photo", slog.Any("error", err))
			return facesResult{}, Errorf(CodeFailed, "%s can't be read", p.ID)
		}
		if len(faces) > 0 {
			break
		}
	}
	result := facesResult{ID: c.idOf(p.ID, photo), Path: c.path(photo.Shown), Faces: []faceRow{}, Total: max(total, len(faces))}
	for i := range faces[:min(len(faces), maxFaces)] {
		face := &faces[i]
		row := faceRow{Eyes: face.Eyes, Width: face.Picture.Width, Height: face.Picture.Height}
		if face.Person != 0 {
			row.Person = c.IDs.Person(face.Person)
		}
		result.Faces = append(result.Faces, row)
		result.images = append(result.images, Image{MIMEType: "image/jpeg", Data: face.Picture.JPEG})
	}
	return result, nil
}

func (r reader) people(ctx context.Context, c *Call, _ noParams) (peopleResult, error) {
	index, err := r.index(ctx, c)
	if err != nil {
		return peopleResult{}, err
	}
	people, err := r.library.People(ctx, c.Folder)
	if err != nil {
		return peopleResult{}, fmt.Errorf("failed to read who is on the photos: %w", err)
	}
	photos := map[int]int{}
	for i := range index.Photos {
		on, _ := ofShot(people, &index.Photos[i])
		for _, person := range slices.Compact(slices.Sorted(slices.Values(on))) {
			photos[person]++
		}
	}
	// The people with the most photos first, as the window lists them.
	found := make([]int, 0, len(photos))
	for person := range photos {
		found = append(found, person)
	}
	slices.SortFunc(found, func(a, b int) int { return cmp.Or(cmp.Compare(photos[b], photos[a]), cmp.Compare(a, b)) })
	result := peopleResult{People: []personRow{}}
	for _, person := range found {
		result.People = append(result.People, personRow{ID: c.IDs.Person(person), Photos: photos[person]})
	}
	return result, nil
}

// similarGroup is a group of similar shots of the folder, with its shots.
type similarGroup struct {
	key    string
	photos []*Photo
	keep   []bool
}

// similarGroups returns the groups in the order of their first shot.
func (r reader) similarGroups(ctx context.Context, c *Call) ([]similarGroup, error) {
	index, err := r.index(ctx, c)
	if err != nil {
		return nil, err
	}
	groups, err := r.library.Groups(ctx, c.Folder)
	if err != nil {
		return nil, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	var found []similarGroup
	at := map[string]int{}
	for i := range index.Photos {
		group, ok := ofShot(groups, &index.Photos[i])
		if !ok {
			continue
		}
		n, known := at[group.Key]
		if !known {
			n = len(found)
			at[group.Key] = n
			found = append(found, similarGroup{key: group.Key})
		}
		found[n].photos = append(found[n].photos, &index.Photos[i])
		found[n].keep = append(found[n].keep, group.Keep)
	}
	return found, nil
}

func (r reader) similar(ctx context.Context, c *Call, p pageParams) (similarResult, error) {
	found, err := r.similarGroups(ctx, c)
	if err != nil {
		return similarResult{}, err
	}
	start, end, err := p.window(len(found))
	if err != nil {
		return similarResult{}, err
	}
	result := similarResult{Groups: []groupRow{}, Total: len(found), start: start}
	for _, group := range found[start:end] {
		row := groupRow{Group: c.IDs.Group(group.key)}
		for i, photo := range group.photos {
			row.Photos = append(row.Photos, groupPhoto{ID: c.IDs.Photo(photo.Shown), Path: c.path(photo.Shown), Keep: group.keep[i]})
		}
		result.Groups = append(result.Groups, row)
	}
	if end < len(found) {
		result.Next = strconv.Itoa(end)
	}
	return result, nil
}

func (r reader) rankings(ctx context.Context, c *Call, p pageParams) (rankingsResult, error) {
	// Every ranking is of one person, so without faces there is nothing to tell.
	if !c.Allows(permission.Faces) {
		return rankingsResult{}, Errorf(CodeRefused, "who is on the photos is switched off for this program")
	}
	index, err := r.index(ctx, c)
	if err != nil {
		return rankingsResult{}, err
	}
	stored, err := r.library.Rankings(ctx, c.Folder)
	if err != nil {
		return rankingsResult{}, fmt.Errorf("failed to read the rankings: %w", err)
	}
	shown := map[string]string{} // by file
	for i := range index.Photos {
		for _, file := range index.Photos[i].Files {
			shown[file] = index.Photos[i].Shown
		}
	}
	// Photos that have left the folder are left out, and with them empty rankings.
	var found []Ranking
	for _, ranking := range stored {
		var files []string
		seen := map[string]bool{}
		for _, file := range ranking.Files {
			if photo, ok := shown[file]; ok && !seen[photo] {
				seen[photo] = true
				files = append(files, photo)
			}
		}
		if len(files) > 0 {
			found = append(found, Ranking{Person: ranking.Person, Files: files})
		}
	}
	start, end, err := p.window(len(found))
	if err != nil {
		return rankingsResult{}, err
	}
	result := rankingsResult{Rankings: []rankingRow{}, Total: len(found), start: start}
	for _, ranking := range found[start:end] {
		row := rankingRow{Person: c.IDs.Person(ranking.Person)}
		for _, file := range ranking.Files {
			row.Photos = append(row.Photos, rankedPhoto{ID: c.IDs.Photo(file), Path: c.path(file)})
		}
		result.Rankings = append(result.Rankings, row)
	}
	if end < len(found) {
		result.Next = strconv.Itoa(end)
	}
	return result, nil
}
