package actions

import (
	"cmp"
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The tools that only read. They answer with ids, give the path of a file only to
// a caller that is Named, and leave out people and faces where the person
// switched them off.

const (
	pageRows    = 50  // of photos_list without a limit
	maxPageRows = 100 // of photos_list
	maxDetails  = 20  // photos of one photo_details call
	maxPictures = 4   // of one photo_view call
	maxIssues   = 10  // of one photo: a model can answer with any number
)

// The values of a photo's flag.
const (
	flagPicked    = "picked"
	flagRejected  = "rejected"
	flagUnflagged = "unflagged" // a filter only
)

// The orders of photos_list.
const (
	orderTime  = "time"
	orderScore = "score"
	orderStars = "stars"
)

type noParams struct{}

type summaryResult struct {
	Photos     int      `json:"photos" sees:"exposure"`
	Videos     int      `json:"videos" sees:"exposure"`
	Picked     int      `json:"picked" sees:"marks"`
	Rejected   int      `json:"rejected" sees:"marks"`
	Rated      int      `json:"rated" sees:"marks"`
	Exported   int      `json:"exported" sees:"marks"`
	Analyzed   int      `json:"analyzed" sees:"ai"`
	First      string   `json:"first_taken,omitempty" sees:"exposure"`
	Last       string   `json:"last_taken,omitempty" sees:"exposure"`
	Unreadable int      `json:"unreadable,omitempty" sees:"-"`
	Analysis   Analyses `json:"analysis_possible" sees:"-"`
}

type listParams struct {
	Flag     string `json:"flag,omitempty" jsonschema:"only photos that are picked, rejected or unflagged"`
	MinStars int    `json:"min_stars,omitempty" jsonschema:"only photos with at least this many stars, 1 to 5"`
	Exported *bool  `json:"exported,omitempty" jsonschema:"only photos that were exported, or only those that were not"`
	Video    *bool  `json:"video,omitempty" jsonschema:"only videos, or no videos"`
	Person   string `json:"person,omitempty" jsonschema:"only photos with this person, by id"`
	Group    string `json:"group,omitempty" jsonschema:"only photos of this group of similar shots, by id"`
	Order    string `json:"order,omitempty" jsonschema:"time (default), score or stars"`
	Reverse  bool   `json:"reverse,omitempty" jsonschema:"newest, best scored or most stars first"`
	Limit    int    `json:"limit,omitempty" jsonschema:"rows to answer with, 1 to 100, 50 without"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"next_cursor of the answer before"`
}

type photoRow struct {
	ID       string   `json:"id" sees:"-"`
	Path     string   `json:"path,omitempty" sees:"names"`
	Time     string   `json:"taken" sees:"exposure"`
	FileDate bool     `json:"taken_is_file_date,omitempty" sees:"exposure"`
	Video    bool     `json:"video,omitempty" sees:"exposure"`
	Flag     string   `json:"flag,omitempty" sees:"marks"`
	Stars    int      `json:"stars,omitempty" sees:"marks"`
	Exported bool     `json:"exported,omitempty" sees:"marks"`
	Score    float64  `json:"score,omitempty" sees:"ai"`
	Faces    int      `json:"faces,omitempty" sees:"ai"`
	People   []string `json:"people,omitempty" sees:"people"`
	Group    string   `json:"group,omitempty" sees:"ai"`
	Keep     bool     `json:"stays_of_group,omitempty" sees:"ai"`
}

type listResult struct {
	Rows  []photoRow `json:"photos" sees:"-"`
	Total int        `json:"total" sees:"-"` // photos that match, on all pages
	Next  string     `json:"next_cursor,omitempty" sees:"-"`
	start int
}

// RowCount implements Rows.
func (r listResult) RowCount() int { return len(r.Rows) }

// FirstRows implements Rows.
func (r listResult) FirstRows(n int) any {
	r.Rows = r.Rows[:n]
	r.Next = strconv.Itoa(r.start + n)
	return r
}

type detailsParams struct {
	IDs []string `json:"ids" jsonschema:"ids of up to 20 photos; a connected program may give their paths instead"`
}

type detailsAI struct {
	Overall     float64         `json:"overall,omitempty" sees:"ai"`
	Aesthetic   float64         `json:"aesthetic,omitempty" sees:"ai"`
	Composition float64         `json:"composition,omitempty" sees:"ai"`
	Sharpness   float64         `json:"sharpness,omitempty" sees:"ai"`
	Face        float64         `json:"face_sharpness,omitempty" sees:"ai"`
	Faces       int             `json:"faces,omitempty" sees:"ai"`
	EyesClosed  int             `json:"faces_with_eyes_maybe_closed,omitempty" sees:"ai"`
	Scene       UntrustedText   `json:"untrusted_scene,omitempty" sees:"ai"`
	Description UntrustedText   `json:"untrusted_text,omitempty" sees:"ai"`
	Issues      []UntrustedText `json:"untrusted_issues,omitempty" sees:"ai"`
}

type detailsRow struct {
	ID       string     `json:"id" sees:"-"`
	Path     string     `json:"path,omitempty" sees:"names"`
	Time     string     `json:"taken" sees:"exposure"`
	FileDate bool       `json:"taken_is_file_date,omitempty" sees:"exposure"`
	Video    bool       `json:"video,omitempty" sees:"exposure"`
	Width    int        `json:"width,omitempty" sees:"exposure"`
	Height   int        `json:"height,omitempty" sees:"exposure"`
	Bytes    int64      `json:"bytes" sees:"exposure"`
	Aperture string     `json:"aperture,omitempty" sees:"exposure"`
	Shutter  string     `json:"shutter,omitempty" sees:"exposure"`
	ISO      string     `json:"iso,omitempty" sees:"exposure"`
	Flag     string     `json:"flag,omitempty" sees:"marks"`
	Stars    int        `json:"stars,omitempty" sees:"marks"`
	Exported bool       `json:"exported,omitempty" sees:"marks"`
	AI       *detailsAI `json:"ai,omitempty" sees:"ai"`
}

type detailsResult struct {
	Photos []detailsRow `json:"photos" sees:"-"`
}

type viewParams struct {
	IDs []string `json:"ids" jsonschema:"ids of up to 4 photos; a connected program may give their paths instead"`
}

type pictureRow struct {
	ID     string `json:"id" sees:"-"`
	Path   string `json:"path,omitempty" sees:"names"`
	Width  int    `json:"width" sees:"pictures"`
	Height int    `json:"height" sees:"pictures"`
}

type viewResult struct {
	Photos []pictureRow `json:"photos" sees:"-"` // in the order of the pictures
	images []Image
}

// Pictures implements Pictured.
func (r viewResult) Pictures() []Image { return r.images }

type jobRow struct {
	Kind  string `json:"kind" sees:"-"`
	State string `json:"state" sees:"-"`
	Done  int64  `json:"done" sees:"-"`
	Total int64  `json:"total,omitempty" sees:"-"`
	Unit  string `json:"unit,omitempty" sees:"-"`
}

type jobsResult struct {
	Jobs []jobRow `json:"jobs" sees:"-"`
}

type instructionsResult struct {
	Instructions string `json:"instructions" sees:"instructions"`
}

// reader holds what the tools read from, and which callers wait for a request.
type reader struct {
	library Library
	waiting *sync.Map // by caller id
	work    *work     // what callers started
}

func flagOf(photo *Photo) string {
	switch {
	case photo.Picked:
		return flagPicked
	case photo.Rejected:
		return flagRejected
	}
	return ""
}

// idOf returns the id to answer with for a photo that was asked for as given.
func (c *Call) idOf(given string, photo *Photo) string {
	if c.Names {
		return c.IDs.Photo(photo.Shown)
	}
	return given
}

// ofShot returns what is known of a photo: of the file that stands for it, or
// else of its RAW.
func ofShot[T any](byFile map[string]T, photo *Photo) (value T, ok bool) {
	for _, file := range photo.Files {
		if value, ok = byFile[file]; ok {
			return value, true
		}
	}
	return value, false
}

func (r reader) index(ctx context.Context, c *Call) (Listing, error) {
	folder, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return Listing{}, fmt.Errorf("failed to list the photos: %w", err)
	}
	return folder, nil
}

func (r reader) summary(ctx context.Context, c *Call, _ noParams) (summaryResult, error) {
	index, err := r.index(ctx, c)
	if err != nil {
		return summaryResult{}, err
	}
	scores, err := r.library.Scores(ctx, c.Folder)
	if err != nil {
		return summaryResult{}, fmt.Errorf("failed to read the scores: %w", err)
	}
	result := summaryResult{Unreadable: index.Unreadable, Analysis: r.library.CanAnalyze(ctx)}
	for i := range index.Photos {
		photo := &index.Photos[i]
		if photo.Video {
			result.Videos++
		} else {
			result.Photos++
		}
		for _, marked := range []struct {
			is    bool
			count *int
		}{{photo.Picked, &result.Picked}, {photo.Rejected, &result.Rejected}, {photo.Stars > 0, &result.Rated}, {photo.Exported, &result.Exported}} {
			if marked.is {
				*marked.count++
			}
		}
		if _, ok := ofShot(scores, photo); ok {
			result.Analyzed++
		}
		if result.First == "" || photo.TakenAt < result.First {
			result.First = photo.TakenAt
		}
		result.Last = max(result.Last, photo.TakenAt)
	}
	return result, nil
}

// wanted checks the parameters of photos_list and returns the place its answer
// starts at.
func (p *listParams) wanted() (start int, err error) {
	if !slices.Contains([]string{"", flagPicked, flagRejected, flagUnflagged}, p.Flag) {
		return 0, Errorf(CodeInvalid, "flag is picked, rejected or unflagged")
	}
	if p.Order = cmp.Or(p.Order, orderTime); !slices.Contains([]string{orderTime, orderScore, orderStars}, p.Order) {
		return 0, Errorf(CodeInvalid, "order is time, score or stars")
	}
	if p.MinStars < 0 || p.MinStars > 5 {
		return 0, Errorf(CodeInvalid, "min_stars is 1 to 5")
	}
	if p.Limit < 0 || p.Limit > maxPageRows {
		return 0, Errorf(CodeInvalid, "limit is 1 to %d", maxPageRows)
	}
	p.Limit = cmp.Or(p.Limit, pageRows)
	return cursorStart(p.Cursor)
}

// cursorStart returns the row a cursor stands for.
func cursorStart(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	start, err := strconv.Atoi(cursor)
	if err != nil || start < 0 {
		return 0, Errorf(CodeInvalid, "the cursor is not one that an answer gave")
	}
	return start, nil
}

// listed is a photo of the list before it has its id: ids are only given to
// rows that are sent.
type listed struct {
	photo  *Photo
	score  Score
	people []int
	group  Group
	inOne  bool // in a group
}

func (p *listParams) matches(l *listed) bool {
	photo := l.photo
	switch {
	case p.Flag == flagPicked && !photo.Picked, p.Flag == flagRejected && !photo.Rejected,
		p.Flag == flagUnflagged && (photo.Picked || photo.Rejected):
		return false
	case photo.Stars < p.MinStars:
		return false
	case p.Exported != nil && photo.Exported != *p.Exported:
		return false
	case p.Video != nil && photo.Video != *p.Video:
		return false
	}
	return true
}

func (p *listParams) order(a, b listed) int {
	var by int
	switch p.Order {
	case orderScore:
		by = cmp.Compare(a.score.Overall, b.score.Overall)
	case orderStars:
		by = cmp.Compare(a.photo.Stars, b.photo.Stars)
	}
	by = cmp.Or(by, strings.Compare(a.photo.TakenAt, b.photo.TakenAt))
	if p.Reverse {
		return -by
	}
	return by
}

func (r reader) list(ctx context.Context, c *Call, p listParams) (listResult, error) {
	start, err := p.wanted()
	if err != nil {
		return listResult{}, err
	}
	faces := c.Allows(permission.Faces)
	var person int
	var group string
	if p.Person != "" {
		if !faces {
			return listResult{}, Errorf(CodeRefused, "who is on the photos is switched off for this program")
		}
		if person, err = c.IDs.PersonCluster(p.Person); err != nil {
			return listResult{}, err
		}
	}
	if p.Group != "" {
		if group, err = c.IDs.GroupKey(p.Group); err != nil {
			return listResult{}, err
		}
	}

	index, err := r.index(ctx, c)
	if err != nil {
		return listResult{}, err
	}
	scores, err := r.library.Scores(ctx, c.Folder)
	if err != nil {
		return listResult{}, fmt.Errorf("failed to read the scores: %w", err)
	}
	groups, err := r.library.Groups(ctx, c.Folder)
	if err != nil {
		return listResult{}, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	var people map[string][]int
	if faces {
		if people, err = r.library.People(ctx, c.Folder); err != nil {
			return listResult{}, fmt.Errorf("failed to read who is on the photos: %w", err)
		}
	}

	var found []listed
	for i := range index.Photos {
		l := listed{photo: &index.Photos[i]}
		l.score, _ = ofShot(scores, l.photo)
		l.people, _ = ofShot(people, l.photo)
		l.group, l.inOne = ofShot(groups, l.photo)
		if p.matches(&l) && (p.Person == "" || slices.Contains(l.people, person)) &&
			(p.Group == "" || l.inOne && l.group.Key == group) {
			found = append(found, l)
		}
	}
	slices.SortStableFunc(found, p.order)

	result := listResult{Rows: []photoRow{}, Total: len(found), start: start}
	if start >= len(found) {
		return result, nil
	}
	end := min(start+p.Limit, len(found))
	for _, l := range found[start:end] {
		row := photoRow{
			ID: c.IDs.Photo(l.photo.Shown), Path: c.path(l.photo.Shown), Time: l.photo.TakenAt, FileDate: l.photo.DateFromFile, Video: l.photo.Video,
			Flag: flagOf(l.photo), Stars: l.photo.Stars, Exported: l.photo.Exported, Score: l.score.Overall,
		}
		if faces {
			row.Faces = l.score.Faces
			for _, cluster := range l.people {
				row.People = append(row.People, c.IDs.Person(cluster))
			}
		}
		if l.inOne {
			row.Group, row.Keep = c.IDs.Group(l.group.Key), l.group.Keep
		}
		result.Rows = append(result.Rows, row)
	}
	if end < len(found) {
		result.Next = strconv.Itoa(end)
	}
	return result, nil
}

// photoIDForm is how a list writes the id of a photo.
var photoIDForm = regexp.MustCompile(`^p[0-9]+$`)

// named returns the photos of the folder that have the ids, in their order. A
// Named caller may give paths for ids, in full or below the folder. A path is
// only compared with the list, and the disk is never asked about it.
func (r reader) named(ctx context.Context, c *Call, ids []string, most int) ([]*Photo, error) {
	if len(ids) == 0 || len(ids) > most {
		return nil, Errorf(CodeInvalid, "name 1 to %d photos", most)
	}
	paths := make([]string, len(ids))
	for i, id := range ids {
		path, err := c.IDs.PhotoPath(id)
		switch {
		case err == nil:
		case !c.Names:
			return nil, err
		case filepath.IsAbs(id):
			path = filepath.Clean(id)
		default:
			path = filepath.Join(c.Folder, id)
		}
		paths[i] = path
	}
	index, err := r.index(ctx, c)
	if err != nil {
		return nil, err
	}
	byFile := map[string]*Photo{}
	for i := range index.Photos {
		for _, file := range index.Photos[i].Files {
			byFile[file] = &index.Photos[i]
		}
	}
	photos := make([]*Photo, len(ids))
	for i, path := range paths {
		photo, ok := byFile[path]
		if !ok {
			// An id stands for a photo only after a list has given it out.
			if c.Names && photoIDForm.MatchString(ids[i]) {
				return nil, Errorf(CodeUnknownID, "there is no photo with the id %s yet: list the photos first, or give its file name", truncate(ids[i], maxReason))
			}
			return nil, Errorf(CodeUnknownID, "the photo %s is not in the folder", truncate(ids[i], maxReason))
		}
		photos[i] = photo
	}
	return photos, nil
}

func (r reader) details(ctx context.Context, c *Call, p detailsParams) (detailsResult, error) {
	photos, err := r.named(ctx, c, p.IDs, maxDetails)
	if err != nil {
		return detailsResult{}, err
	}
	faces := c.Allows(permission.Faces)
	result := detailsResult{Photos: make([]detailsRow, 0, len(photos))}
	for i, photo := range photos {
		// A slow drive can make every photo take long.
		if err := ctx.Err(); err != nil {
			return detailsResult{}, err
		}
		row := detailsRow{
			ID: c.idOf(p.IDs[i], photo), Path: c.path(photo.Shown), Time: photo.TakenAt, FileDate: photo.DateFromFile, Video: photo.Video,
			Width: photo.Width, Height: photo.Height, Bytes: photo.Size,
			Flag: flagOf(photo), Stars: photo.Stars, Exported: photo.Exported,
		}
		if !photo.Video {
			taken, err := r.library.Exposure(ctx, photo.Shown)
			if err != nil {
				return detailsResult{}, fmt.Errorf("failed to read how a photo was taken: %w", err)
			}
			row.Aperture, row.Shutter, row.ISO = taken.Aperture, taken.Shutter, taken.ISO
		}
		if row.AI, err = r.opinion(ctx, photo, faces); err != nil {
			return detailsResult{}, err
		}
		result.Photos = append(result.Photos, row)
	}
	return result, nil
}

// opinion returns what the AI says of a photo, or nil.
func (r reader) opinion(ctx context.Context, photo *Photo, faces bool) (*detailsAI, error) {
	for _, file := range photo.Files {
		o, err := r.library.Opinion(ctx, file)
		if err != nil {
			return nil, fmt.Errorf("failed to read what the AI says: %w", err)
		}
		if o == nil {
			continue
		}
		ai := &detailsAI{
			Overall: o.Overall, Aesthetic: o.Aesthetic, Composition: o.Composition, Sharpness: o.Sharpness,
			Scene: UntrustedText(o.Scene), Description: UntrustedText(o.Description),
		}
		for _, issue := range o.Issues[:min(len(o.Issues), maxIssues)] {
			ai.Issues = append(ai.Issues, UntrustedText(issue))
		}
		if faces {
			ai.Face, ai.Faces, ai.EyesClosed = o.Face, o.Faces, o.EyesClosed
		}
		return ai, nil
	}
	return nil, nil
}

func (r reader) view(ctx context.Context, c *Call, p viewParams) (viewResult, error) {
	photos, err := r.named(ctx, c, p.IDs, maxPictures)
	if err != nil {
		return viewResult{}, err
	}
	result := viewResult{Photos: make([]pictureRow, 0, len(photos))}
	for i, photo := range photos {
		if photo.Video {
			return viewResult{}, Errorf(CodeInvalid, "%s is a video, which has no picture to look at", p.IDs[i])
		}
		if err := ctx.Err(); err != nil {
			return viewResult{}, err
		}
		picture, err := r.library.Picture(ctx, photo.Shown)
		if err != nil {
			if ctx.Err() != nil {
				return viewResult{}, ctx.Err()
			}
			// The error can name the file, so it goes to the log and not to the caller.
			logger.Log.Warn("tool: no picture of a photo", slog.Any("error", err))
			return viewResult{}, Errorf(CodeFailed, "%s can't be read; ask for the others without it", p.IDs[i])
		}
		result.Photos = append(result.Photos, pictureRow{ID: c.idOf(p.IDs[i], photo), Path: c.path(photo.Shown), Width: picture.Width, Height: picture.Height})
		result.images = append(result.images, Image{MIMEType: "image/jpeg", Data: picture.JPEG})
	}
	return result, nil
}

// jobs lists the work on the caller's folder. What a job says about itself is
// left out: it can name files.
func (r reader) jobs(_ context.Context, c *Call, _ noParams) (jobsResult, error) {
	result := jobsResult{Jobs: []jobRow{}}
	all := r.library.Jobs()
	for i := range all {
		job := &all[i]
		if !below(job.Dir, c.Folder) {
			continue
		}
		result.Jobs = append(result.Jobs, jobRow{
			Kind: job.Kind, State: string(job.State), Done: job.Done, Total: job.Total, Unit: job.Unit,
		})
	}
	return result, nil
}

// below reports whether a job's folder is the caller's or one inside it.
func below(dir, folder string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(folder, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (r reader) instructions(ctx context.Context, _ *Call, _ noParams) (instructionsResult, error) {
	text, err := r.library.Instructions(ctx)
	if err != nil {
		return instructionsResult{}, fmt.Errorf("failed to read the instructions: %w", err)
	}
	return instructionsResult{Instructions: text}, nil
}
