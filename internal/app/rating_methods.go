package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/ratings"
	"cullsnap/internal/review"
	"path/filepath"
)

// ratingsInXMPKey holds "false" once the person has switched the rating files
// off. Not "ratingsInXMP": the step before the switch existed stored "false"
// under that name for everyone.
const ratingsInXMPKey = "saveRatingsInXMP"

// ratingsDeps is what the service of the rating files gets from the app.
func (a *App) ratingsDeps() ratings.Deps {
	return ratings.Deps{
		Store: a.store,
		Locks: &a.locks,
		Host:  &a.work,
		Settings: func() ratings.Settings {
			cfg := a.config()
			return ratings.Settings{Enabled: cfg.RatingsInXMP, CacheDir: cfg.CacheDir}
		},
	}
}

// CheckRatingFiles compares the open folder again, as the window does when it
// gets the focus back, unless that was done a moment ago.
func (a *App) CheckRatingFiles(dirPath string) (err error) {
	_, end, err := a.begin("rating file check")
	if err != nil {
		return err
	}
	defer end(&err)
	a.ratings.Check(dirPath)
	return nil
}

// ShownRatingQuestion records that the window has put the question about the
// differing stars of a folder on screen. Reading the state is not that: another
// message can be in its place.
func (a *App) ShownRatingQuestion(dirPath string) (err error) {
	_, end, err := a.begin("rating question shown")
	if err != nil {
		return err
	}
	defer end(&err)
	a.ratings.ShownQuestion(dirPath)
	return nil
}

// GetRatingFiles returns the state of the rating files below a folder.
func (a *App) GetRatingFiles(dirPath string) (_ *ratings.RatingFiles, err error) {
	_, end, err := a.begin("rating file state")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.ratings.State(dirPath)
}

// AnnouncedRatingFiles records that the person has been told about the files.
func (a *App) AnnouncedRatingFiles() (err error) {
	_, end, err := a.begin("rating file notice")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.ratings.Announced()
}

// ResolveRatings settles every photo below a folder whose stars differ from its
// file, with the stars of the files or with those of CullSnap.
func (a *App) ResolveRatings(dirPath string, useFiles bool) (err error) {
	ctx, end, err := a.begin("rating file decision")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.ratings.Resolve(ctx, dirPath, useFiles); err != nil {
		return err
	}
	a.changedForRequest(actions.AskRatings, func(d review.Detail) bool { return filepath.Clean(d.Folder) == filepath.Clean(dirPath) })
	return nil
}

// SaveOlderRatings writes the files for the ratings of a folder that were given
// before CullSnap saved them in files.
func (a *App) SaveOlderRatings(dirPath string) (err error) {
	ctx, end, err := a.begin("saving older ratings")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.ratings.SaveOlder(ctx, dirPath)
}
