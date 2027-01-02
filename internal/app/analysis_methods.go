package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/analysis"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/review"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"slices"
)

func (a *App) engineDeps() analysis.EngineDeps {
	return analysis.EngineDeps{
		Work:            &a.work,
		Store:           a.store,
		Jobs:            &a.jobs,
		Layout:          a.layout,
		Thumbs:          func() *cullImage.ThumbCache { return a.thumbCache },
		AnalysisRunning: func() bool { return a.analyzer.Running() },
	}
}

func (a *App) runnerDeps() analysis.RunnerDeps {
	return analysis.RunnerDeps{
		Work:         &a.work,
		Store:        a.store,
		Jobs:         &a.jobs,
		Layout:       a.layout,
		Thumbs:       func() *cullImage.ThumbCache { return a.thumbCache },
		Engine:       a.engine,
		Results:      a.analysis,
		Descriptions: a.descriptions,
		CloudActive:  a.cloudActive,
		// The move counts the analyses after it says that it copies, see MoveImports.
		Blocked: func() error {
			if a.importsMove.copying.Load() {
				logger.Log.Info("app: AI analysis not started, imported photos are being moved")
				return errMovingImports
			}
			return nil
		},
	}
}

func (a *App) descriptionDeps() analysis.DescriptionDeps {
	return analysis.DescriptionDeps{
		Work:         &a.work,
		Store:        a.store,
		Engine:       a.engine,
		Results:      a.analysis,
		UsageChanged: a.usageChanged,
	}
}

func (a *App) analysisDeps() analysis.Deps {
	return analysis.Deps{
		Store:       a.store,
		Weights:     func() scoring.ScoreWeights { return a.analyzer.ScoreWeights() },
		Thumbs:      func() *cullImage.ThumbCache { return a.thumbCache },
		PathAllowed: func(path string) bool { return a.PathAllowed != nil && a.PathAllowed(path) },
		FullPicture: func() analysis.PictureSource { return a.FullPicture },
		Undescribed: func(folderPath string) []string {
			// With a provider chosen, what is left is told by EstimateCloudRun.
			if a.waitReady() != nil || a.cloudActive() {
				return nil
			}
			return a.descriptions.Undescribed(folderPath)
		},
	}
}

// GetAIResults returns all AI scores and face clusters for a folder.
func (a *App) GetAIResults(folderPath string) (*analysis.AIResults, error) {
	return a.analysis.Results(folderPath)
}

// GetPhotoAIScore returns the AI score and face detections for a single photo.
func (a *App) GetPhotoAIScore(photoPath string) (*analysis.PhotoAIScore, error) {
	return a.analysis.PhotoScore(photoPath)
}

// RenameFaceCluster updates the label for a face cluster.
func (a *App) RenameFaceCluster(clusterID int, label string) error {
	if err := a.analysis.RenamePerson(clusterID, label); err != nil {
		return err
	}
	a.namedForRequest(clusterID, label)
	return nil
}

// MergeFaceClusters merges sourceID into targetID.
func (a *App) MergeFaceClusters(sourceID, targetID int) error {
	if err := a.analysis.MergePeople(sourceID, targetID); err != nil {
		return err
	}
	a.changedForRequest(actions.AskMerge, func(d review.Detail) bool {
		return slices.Contains(d.People, sourceID) && slices.Contains(d.People, targetID)
	})
	return nil
}

// UndoFaceMerge takes back the latest merge into a person: the other one is
// there again with the faces that are still where the merge put them.
func (a *App) UndoFaceMerge(targetID int) (err error) {
	_, end, err := a.begin("undoing a merge of people")
	if err != nil {
		return err
	}
	defer end(&err)
	return a.analysis.UndoMerge(targetID)
}

// FaceMerge is a merge of two people that can be taken back.
type FaceMerge struct {
	// Into is the person the other one went into, or 0 if there is no merge.
	Into int `json:"into"`
	// Name is what the other one was called.
	Name string `json:"name"`
}

// GetLatestFaceMerge returns the merge of a folder that UndoFaceMerge takes
// back first, so that it can be offered until the people are grouped again.
func (a *App) GetLatestFaceMerge(folderPath string) (merge FaceMerge, err error) {
	_, end, err := a.begin("reading the merges of people")
	if err != nil {
		return FaceMerge{}, err
	}
	defer end(&err)
	into, label, err := a.analysis.LatestMerge(folderPath)
	if err != nil {
		return FaceMerge{}, err
	}
	return FaceMerge{Into: int(into), Name: label}, nil
}

// HideFaceCluster sets the hidden flag on a cluster.
func (a *App) HideFaceCluster(clusterID int, hidden bool) error {
	if err := a.analysis.HidePerson(clusterID, hidden); err != nil {
		return err
	}
	if hidden {
		a.changedForRequest(actions.AskHide, func(d review.Detail) bool { return slices.Contains(d.People, clusterID) })
	}
	return nil
}

// GetVLMRankingsForFolder returns all VLM ranking groups for a folder.
//
// Rankings of people who were hidden or merged into someone else are left out.
func (a *App) GetVLMRankingsForFolder(folderPath string) ([]storage.VLMRankingGroupRow, error) {
	return a.analysis.Rankings(folderPath)
}

// GetFaceCrops returns the faces of one photo at its real pixels, the largest first,
// to judge whether the eyes are sharp. A newer call ends the one before, so that only
// the photo that is looked at is decoded.
func (a *App) GetFaceCrops(path string) (faces []analysis.PhotoFace, err error) {
	ctx, end, err := a.begin("faces of a photo")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.analysis.FaceCrops(ctx, path)
}

// GetPersonPicture returns the path of a picture that shows only the face of a
// person, or "" if there is none.
func (a *App) GetPersonPicture(clusterID int) (picture string, err error) {
	ctx, end, err := a.begin("picture of a person")
	if err != nil {
		return "", err
	}
	defer end(&err)
	return a.analysis.PersonPicture(ctx, clusterID)
}
