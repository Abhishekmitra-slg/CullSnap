package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/analysis"
	"cullsnap/internal/dedupe"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/outbound"
	"cullsnap/internal/safely"
	"cullsnap/internal/shoot"
	"cullsnap/internal/vlm"
	"encoding/json"
	"fmt"
)

// agentLibrary is what the tools of internal/actions read of the app. It is not
// App itself, so that none of it becomes a method the window can call. Nothing
// uses it in a run yet: the agent sessions will.
//
// The folder and files it is asked about are the caller's own, which the tools
// take from the folder's list and never from the caller.
type agentLibrary struct{ a *App }

var _ actions.Library = agentLibrary{}

// Photos implements actions.Library. It follows the window in showing a RAW and
// its JPEG as one photo or as two.
func (l agentLibrary) Photos(ctx context.Context, dir string) (actions.Listing, error) {
	index, err := shoot.New(shoot.Deps{Store: l.a.store}).Index(ctx, dir, l.pairs())
	if err != nil {
		return actions.Listing{}, fmt.Errorf("failed to list the folder: %w", err)
	}
	folder := actions.Listing{Photos: make([]actions.Photo, len(index.Photos)), Unreadable: index.Unreadable}
	for i := range index.Photos {
		p := &index.Photos[i]
		folder.Photos[i] = actions.Photo{
			Shown: p.Shown, Files: p.Files, TakenAt: p.TakenAt, DateFromFile: p.DateFromFile, Size: p.Size,
			Width: p.Width, Height: p.Height, Video: p.Video,
			Picked: p.Picked, Rejected: p.Rejected, Exported: p.Exported, Stars: p.Stars,
		}
	}
	return folder, nil
}

// pairs is the window's choice, which it keeps with its layout; without one the
// window shows pairs.
func (l agentLibrary) pairs() bool {
	stored, err := l.a.store.GetConfig(layoutKey)
	if err != nil {
		logger.Log.Warn("app: failed to read the layout", "error", err)
		return true
	}
	layout := struct {
		Pairs *bool `json:"pairs"`
	}{}
	if err := json.Unmarshal([]byte(stored), &layout); err != nil || layout.Pairs == nil {
		return true
	}
	return *layout.Pairs
}

// Scores implements actions.Library.
func (l agentLibrary) Scores(_ context.Context, dir string) (map[string]actions.Score, error) {
	stored, err := l.a.analysis.FolderScores(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get the AI scores: %w", err)
	}
	scores := make(map[string]actions.Score, len(stored))
	for i := range stored {
		// A photo that only waits for its description has no score yet.
		if !analysis.Unmeasured(&stored[i]) {
			scores[stored[i].PhotoPath] = actions.Score{Overall: stored[i].OverallScore, Faces: stored[i].FaceCount}
		}
	}
	return scores, nil
}

// People implements actions.Library. A person is the number of their group of
// faces: names stay with the app.
func (l agentLibrary) People(_ context.Context, dir string) (map[string][]int, error) {
	clusters, err := l.a.store.GetAllFaceClusters(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get face clusters: %w", err)
	}
	photos, err := l.a.store.GetFaceClusterPhotos(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get photos of face clusters: %w", err)
	}
	people := map[string][]int{}
	for i := range clusters {
		if clusters[i].Hidden {
			continue
		}
		for _, path := range photos[clusters[i].ID] {
			people[path] = append(people[path], int(clusters[i].ID))
		}
	}
	return people, nil
}

// Groups implements actions.Library.
func (l agentLibrary) Groups(ctx context.Context, dir string) (map[string]actions.Group, error) {
	stored, err := l.a.moves.SimilarGroups(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	groups := map[string]actions.Group{}
	for g := range stored {
		for i := range stored[g].Shots {
			shot := &stored[g].Shots[i]
			for j := range shot.Files {
				groups[shot.Files[j].Path] = actions.Group{Key: stored[g].Key(), Keep: shot.Keep}
			}
		}
	}
	return groups, nil
}

// Opinion implements actions.Library, with what the inspector shows.
func (l agentLibrary) Opinion(_ context.Context, path string) (*actions.Opinion, error) {
	o, err := l.a.photoOpinion(path)
	if err != nil || o == nil {
		return nil, err
	}
	return &actions.Opinion{
		Overall: o.Overall, Aesthetic: o.Aesthetic, Composition: o.Composition, Sharpness: o.Sharpness, Face: o.Face,
		Faces: o.Faces, EyesClosed: o.EyesClosed, Scene: o.Scene, Description: o.Description, Issues: o.Issues,
	}, nil
}

// Exposure implements actions.Library. A file without these details, or one too
// damaged to read, only leaves them empty.
func (l agentLibrary) Exposure(_ context.Context, path string) (actions.Taken, error) {
	var taken actions.Taken
	err := safely.Do("reading exposure", func() error {
		exif, err := dedupe.ExtractFullEXIF(path)
		if err != nil {
			return err
		}
		taken = actions.Taken{Aperture: exif.Aperture, Shutter: exif.Shutter, ISO: exif.ISO}
		return nil
	})
	if err != nil {
		logger.Log.Debug("app: no camera details", "path", path, "error", err)
	}
	return taken, nil
}

// Picture implements actions.Library. outbound.Make is the only way a picture
// leaves, and the photo is loaded as the analysis loads it.
func (l agentLibrary) Picture(ctx context.Context, path string) (actions.Picture, error) {
	if l.a.thumbCache == nil {
		return actions.Picture{}, fmt.Errorf("there is no picture loader")
	}
	picture, err := outbound.Make(ctx, l.a.thumbCache.LoadForAnalysis, path, outbound.LongEdge)
	if err != nil {
		return actions.Picture{}, fmt.Errorf("failed to make a picture: %w", err)
	}
	return actions.Picture{JPEG: picture.JPEG, Width: picture.Width, Height: picture.Height}, nil
}

// Jobs implements actions.Library.
func (l agentLibrary) Jobs() []jobs.Job { return l.a.jobs.Jobs() }

// Instructions implements actions.Library.
func (l agentLibrary) Instructions(context.Context) (string, error) {
	text, err := l.a.store.GetConfig(vlm.ConfigKeyCustomInstructions)
	if err != nil {
		return "", fmt.Errorf("failed to read the instructions: %w", err)
	}
	return text, nil
}

// CanAnalyze implements actions.Library.
func (l agentLibrary) CanAnalyze(context.Context) actions.Analyses {
	return actions.Analyses{
		Scores: l.a.config().AIScoringEnabled && l.a.analyzer.LocalScoring(),
		// As the window decides it: the engine exists on every system, but does not run on all.
		Descriptions: l.a.engine.Supported() || l.a.cloudActive(),
	}
}

// Shoots implements actions.Library.
func (l agentLibrary) Shoots(context.Context) ([]actions.Shoot, error) {
	shoots, err := l.a.GetRecentShoots()
	if err != nil {
		return nil, fmt.Errorf("failed to read the recent folders: %w", err)
	}
	folders := make([]actions.Shoot, len(shoots))
	for i := range shoots {
		folders[i] = actions.Shoot{Path: shoots[i].Path, Photos: shoots[i].Photos, Date: shoots[i].Date}
	}
	return folders, nil
}

// Settings implements actions.Library. A setting that is not askable is not
// even read for a caller.
func (l agentLibrary) Settings(context.Context) (map[string]string, error) {
	cfg := *l.a.config()
	values := map[string]string{}
	for key, askable := range actions.AskableSettings() {
		if setting, known := appSettings[key]; known && askable {
			values[key] = setting.get(&cfg)
		}
	}
	return values, nil
}
