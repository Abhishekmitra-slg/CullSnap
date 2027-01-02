package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/scanner"
	"fmt"
)

const scanBatchSize = 50

// scanBatchEvent carries the next photos of a scan, in folder order.
type scanBatchEvent struct {
	ScanID string        `json:"scanId"`
	Photos []model.Photo `json:"photos"`
}

// scanCompleteEvent ends a scan and says what it could not show.
type scanCompleteEvent struct {
	ScanID     string `json:"scanId"`
	Total      int    `json:"total"`
	Unreadable int    `json:"unreadable"`
}

// ScanDirectory returns the photos of a folder that fits in one batch. A larger
// folder returns none: all of its batches are streamed as "scan-batch" events,
// the first one included, so that the interface shows them while the scan runs.
// Returning the first batch instead would put it behind the ones streamed before
// the call ends. Emits "scan-complete" when done. Video enrichment runs once
// after the full scan completes.
//
// The caller chooses scanID and finds it in both events: they are sent while the
// call is still running, so an id returned by the call would arrive too late to
// tell them apart from the events of an older scan. Starting a scan cancels the
// one before it, which then returns an error.
func (a *App) ScanDirectory(path, scanID string) (firstBatch []model.Photo, err error) {
	_, end, err := a.begin("folder scan")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	a.stopPreload() // the user has moved on to this folder
	a.replaceInfoRead(nil)
	a.enrichMu.Lock()
	a.enrichPaths = nil
	a.enrichMu.Unlock()

	logger.Log.Info("Scanning directory", "path", path, "scanID", scanID)
	shows := a.folderShows(path)
	defer func() {
		shows(err)
		if err == nil {
			a.openedForRequest(path)
		}
	}()
	_ = a.store.AddRecent(path)
	if a.OnAllowDir != nil {
		a.OnAllowDir(path)
	}

	job := a.jobs.Start(jobScan, path, unitPhotos, nil)
	defer job.Finish(a.appContext(), &err)
	var found int64
	return a.scanDirectory(path, scanID,
		func(name string, data any) {
			switch event := data.(type) {
			case scanBatchEvent:
				found += int64(len(event.Photos))
				job.Progress(found, 0, "")
			case scanCompleteEvent:
				job.Progress(int64(event.Total), int64(event.Total), "")
			}
			a.emit(name, data)
		},
		a.startEnrichment)
}

// scanDirectory does the work of ScanDirectory. Tests pass their own emit and enrich.
func (a *App) scanDirectory(path, scanID string, emit func(name string, data any), enrich func(videoPaths []string)) ([]model.Photo, error) {
	ctx, cancel := a.newScanContext()
	defer cancel()

	var onlyBatch []model.Photo // the whole result of a folder that fits in one batch
	var streaming bool
	var videoPaths, photoPaths []string
	var totalCount int
	var shoot shootSummary

	summary, err := scanner.ScanDirectoryStreamSummary(ctx, path, scanBatchSize, func(batch []model.Photo, done bool) {
		// Collect video paths for enrichment
		for i := range batch {
			photoPaths = append(photoPaths, batch[i].Path)
			if batch[i].IsVideo {
				videoPaths = append(videoPaths, batch[i].Path)
			}
		}
		totalCount += len(batch)
		shoot.add(batch)

		if done && !streaming {
			onlyBatch = batch // the scanner hands over its own copy
			return
		}
		streaming = true

		if len(batch) > 0 && ctx.Err() == nil {
			logger.Log.Debug("Emitting scan-batch", "scanID", scanID, "count", len(batch), "total", totalCount)
			emit("scan-batch", scanBatchEvent{ScanID: scanID, Photos: batch})
		}
	})
	if err != nil {
		return nil, err
	}

	// Held until enrichment has started: a newer scan cannot take over in between,
	// so this one can never cancel the newer scan's enrichment.
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("scan of %s was replaced: %w", path, ctx.Err())
	}

	logger.Log.Debug("Scan complete", "scanID", scanID, "total", totalCount, "videos", len(videoPaths))
	emit("scan-complete", scanCompleteEvent{ScanID: scanID, Total: totalCount, Unreadable: summary.Unreadable})
	a.saveShootSummary(path, shoot)

	// After the photos are on their way: their ratings can take a while.
	a.ratings.OpenedFolder(path, photoPaths)

	// Enrich video durations ONCE (not in PreloadThumbnails)
	if len(videoPaths) > 0 {
		enrich(videoPaths)
	}

	return onlyBatch, nil
}

// newScanContext cancels the running scan and returns the context of a new one.
// Only one folder is shown at a time, so an older scan has no one to report to.
func (a *App) newScanContext() (context.Context, context.CancelFunc) {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if a.scanCancel != nil {
		a.scanCancel()
	}
	ctx, cancel := context.WithCancel(a.appContext())
	a.scanCancel = cancel
	return ctx, cancel
}
