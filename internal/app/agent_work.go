package app

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/analysis"
	"cullsnap/internal/logger"
	"cullsnap/internal/outbound"
	"cullsnap/internal/photofiles"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"slices"

	"github.com/disintegration/imaging"
)

// What the tools read of faces and rankings, and the work they start.

// similarThreshold is how alike shots have to be, as the window searches.
const similarThreshold = 8

// similarFoundEvent tells the window that a search it did not start has ended.
const similarFoundEvent = "similar:found"

// Faces implements actions.Library. A face leaves as every picture does, made by
// outbound.Make from pixels alone.
func (l agentLibrary) Faces(ctx context.Context, dir, path string) ([]actions.Face, int, error) {
	crops, err := l.a.analysis.FaceCropsAlongside(ctx, path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to cut out the faces: %w", err)
	}
	if len(crops) == 0 {
		return nil, 0, nil
	}
	// Not every face is cut out, so the number comes from what is stored.
	stored, err := l.a.store.GetFaceDetections(path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count the faces: %w", err)
	}
	people, err := l.shownPeople(dir)
	if err != nil {
		return nil, 0, err
	}
	load := func(_ context.Context, file string) (image.Image, error) { return imaging.Open(file) }
	faces := make([]actions.Face, 0, len(crops))
	for i := range crops {
		picture, err := outbound.Make(ctx, load, crops[i].Picture, outbound.LongEdge)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to make a picture of a face: %w", err)
		}
		face := actions.Face{
			Picture: actions.Picture{JPEG: picture.JPEG, Width: picture.Width, Height: picture.Height},
			Eyes:    crops[i].Eyes,
		}
		if _, shown := people[crops[i].ClusterID]; shown {
			face.Person = crops[i].ClusterID
		}
		faces = append(faces, face)
	}
	return faces, len(stored), nil
}

// shownPeople returns the names of the people of a folder who are not hidden, by
// their numbers. The names stay with the app.
func (l agentLibrary) shownPeople(dir string) (map[int]string, error) {
	clusters, err := l.a.store.GetAllFaceClusters(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get face clusters: %w", err)
	}
	people := make(map[int]string, len(clusters))
	for i := range clusters {
		if !clusters[i].Hidden {
			people[int(clusters[i].ID)] = clusters[i].Label
		}
	}
	return people, nil
}

// Rankings implements actions.Library. Rankings are stored by a person's name,
// which is turned into the person's number here.
func (l agentLibrary) Rankings(_ context.Context, dir string) ([]actions.Ranking, error) {
	stored, err := l.a.analysis.Rankings(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get the rankings: %w", err)
	}
	people, err := l.shownPeople(dir)
	if err != nil {
		return nil, err
	}
	numbers := make(map[string]int, len(people))
	for number, name := range people {
		numbers[name] = number
	}
	rankings := make([]actions.Ranking, 0, len(stored))
	for i := range stored {
		person, known := numbers[stored[i].GroupLabel]
		if !known || len(stored[i].Rankings) == 0 {
			continue
		}
		rows := slices.Clone(stored[i].Rankings)
		slices.SortStableFunc(rows, func(a, b storage.VLMRankingRow) int { return cmp.Compare(a.Rank, b.Rank) })
		ranking := actions.Ranking{Person: person, Files: make([]string, len(rows))}
		for j := range rows {
			ranking.Files[j] = rows[j].PhotoPath
		}
		rankings = append(rankings, ranking)
	}
	slices.SortFunc(rankings, func(a, b actions.Ranking) int { return cmp.Compare(a.Person, b.Person) })
	return rankings, nil
}

// StartAnalysis implements actions.Library. It sends nothing anywhere: only a
// run that the person confirmed does.
func (l agentLibrary) StartAnalysis(_ context.Context, dir string) (func() bool, error) {
	if err := l.a.analyzer.Preflight(l.a.config().AIScoringEnabled, false); err != nil {
		// CullSnap's own words, which name no file.
		return nil, actions.Errorf(actions.CodeRefused, "%s", err.Error())
	}
	stop, err := l.a.analyzer.BeginIdle(dir)
	switch {
	case errors.Is(err, analysis.ErrBusy):
		return nil, actions.Errorf(actions.CodeBusy, "an analysis runs already, wait for it to end")
	case errors.Is(err, errMovingImports):
		return nil, actions.Errorf(actions.CodeBusy, "imported photos are being moved, try again later")
	case err != nil:
		return nil, fmt.Errorf("failed to start the analysis: %w", err)
	}
	return stop, nil
}

// PaidAnalysisReady implements actions.Library.
func (l agentLibrary) PaidAnalysisReady(context.Context) (bool, error) {
	return l.a.cloudActive(), nil
}

// RatingConflicts implements actions.Library.
func (l agentLibrary) RatingConflicts(_ context.Context, dir string) ([]string, error) {
	state, err := l.a.ratings.State(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read the rating files: %w", err)
	}
	var conflicts []string
	for photo, problem := range state.Photos {
		if problem == storage.SidecarConflict {
			conflicts = append(conflicts, photo)
		}
	}
	return conflicts, nil
}

// FindSimilar implements actions.Library.
func (l agentLibrary) FindSimilar(ctx context.Context, dir string) (func() bool, error) {
	chosen, err := l.a.moves.KeepChosen(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	if chosen {
		return nil, actions.Errorf(actions.CodeRefused, "the person has chosen which shots stay, which a new search would forget")
	}
	// Not the call's context: the search goes on after the call has answered.
	run, stop, err := l.a.moves.PrepareSearch(l.a.appContext(), dir, similarThreshold)
	if errors.Is(err, photofiles.ErrRunning) {
		return nil, actions.Errorf(actions.CodeBusy, "another search or move runs, wait for it to end")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to start the search: %w", err)
	}
	over := make(chan struct{})
	started := l.a.runInBackground("similar search of a tool", func(context.Context) {
		defer close(over)
		if err := run(); err != nil {
			logger.Log.Info("app: a search that a tool started did not end well", slog.Any("error", err))
			return
		}
		l.a.emit(similarFoundEvent, map[string]string{"dir": dir})
	}, nil)
	if !started {
		stop()
		// To give back the search's turn.
		_ = run()
		return nil, actions.Errorf(actions.CodeRefused, "CullSnap is closing")
	}
	return func() bool {
		select {
		case <-over:
			return false
		default:
			stop()
			return true
		}
	}, nil
}
