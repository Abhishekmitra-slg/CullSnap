package app

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/model"
	"cullsnap/internal/photoinfo"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"cullsnap/internal/storage"
	"fmt"
	"sync"
)

const (
	// photoInfoReaders is low, so that reading a USB drive does not slow down viewing.
	photoInfoReaders = 2
	// photoInfoBatch is how many results are saved together.
	photoInfoBatch = 50
	// photoInfoEvent tells the window that GetPhotoInfo knows more.
	photoInfoEvent = "photo-info-ready"
)

// PhotoInfo says when a photo was taken and how large it is.
type PhotoInfo struct {
	Path string `json:"path"`
	// TakenAt is a local time such as "2026-05-01T14:03:09.25", which sorts as text.
	TakenAt string `json:"takenAt"`
	// DateFromFile is set if the photo has no capture time and TakenAt is the date of
	// the file.
	DateFromFile bool `json:"dateFromFile"`
	Width        int  `json:"width"`
	Height       int  `json:"height"`
	Orientation  int  `json:"orientation"`
}

// photoInfoRead is replaced in tests.
var photoInfoRead = photoinfo.Read

// GetPhotoInfo answers at once with what is already known about the photos of a folder.
// Photos that ReadPhotoInfo has not read, or that have changed since, are left out.
func (a *App) GetPhotoInfo(dir string) (infos []PhotoInfo, err error) {
	_, end, err := a.begin("photo information")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	photos, stored, err := a.photosAndInfo(dir)
	if err != nil {
		return nil, err
	}
	infos = []PhotoInfo{}
	for i := range photos {
		p := &photos[i]
		s, ok := stored[p.Path]
		if !ok || !sameContent(s, p) {
			continue
		}
		info := PhotoInfo{Path: p.Path, TakenAt: s.TakenAt, Width: s.Width, Height: s.Height, Orientation: s.Orientation}
		if info.TakenAt == "" {
			info.TakenAt, info.DateFromFile = p.TakenAt.Format("2006-01-02T15:04:05.000"), true
		}
		infos = append(infos, info)
	}
	return infos, nil
}

// ReadPhotoInfo reads the capture time and size of the photos of a folder that are not
// known yet, and sends one "photo-info-ready" event at the end. It returns early, without
// an error, when another folder is opened.
func (a *App) ReadPhotoInfo(dir string) (err error) {
	ctx, end, err := a.begin("reading dates")
	if err != nil {
		return err
	}
	defer end(&err)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.replaceInfoRead(cancel)

	photos, stored, err := a.photosAndInfo(dir)
	if err != nil {
		return err
	}
	var pending []model.Photo
	for i := range photos {
		p := &photos[i]
		if s, ok := stored[p.Path]; !p.IsVideo && (!ok || !sameContent(s, p)) {
			pending = append(pending, *p)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	logger.Log.Debug("app: reading photo information", "path", dir, "photos", len(pending))
	job := a.jobs.Start(jobDates, dir, unitPhotos, nil)
	defer job.Finish(ctx, &err)

	work := make(chan *model.Photo)
	results := make(chan *storage.PhotoInfo) // nil for a photo that failed
	var readers sync.WaitGroup
	for range photoInfoReaders {
		readers.Go(func() {
			for p := range work {
				var info photoinfo.Info
				// A photo that makes a reader panic must not end the app.
				err := safely.Do("reading photo information", func() (err error) {
					info, err = photoInfoRead(p.Path)
					return err
				})
				if err != nil {
					// Not stored, so it is tried again: the drive may just have been busy.
					logger.Log.Debug("app: photo information not read", "path", p.Path, "error", err)
					results <- nil
					continue
				}
				results <- &storage.PhotoInfo{
					Path: p.Path, FileSize: p.Size, FileModified: p.TakenAt.UnixNano(),
					TakenAt: info.TakenAt, Width: info.Width, Height: info.Height, Orientation: info.Orientation,
				}
			}
		})
	}
	go func() {
		defer close(results)
		defer readers.Wait()
		defer close(work)
		for i := range pending {
			select {
			case work <- &pending[i]:
			case <-ctx.Done():
				return
			}
		}
	}()

	var batch []storage.PhotoInfo
	var saveErr error
	save := func() {
		if err := a.store.SavePhotoInfos(batch); err != nil {
			saveErr = err
		}
		batch = batch[:0]
	}
	// The results are read to the end also after a failure, so that no reader is left
	// waiting.
	read, failed := 0, 0
	for info := range results {
		read++
		job.Progress(int64(read), int64(len(pending)), "")
		if info == nil {
			failed++
			continue
		}
		batch = append(batch, *info)
		if len(batch) == photoInfoBatch {
			save()
		}
	}
	save()
	if failed > 0 {
		reportFailures(ctx, job, read-failed, "The date and size of "+countedPhotos(failed)+" could not be read.")
	}
	if saveErr != nil {
		return saveErr
	}
	if ctx.Err() == nil {
		a.emit(photoInfoEvent, map[string]string{"dir": dir})
	}
	return nil
}

// photosAndInfo lists the files of a folder and what is stored about them.
func (a *App) photosAndInfo(dir string) ([]model.Photo, map[string]storage.PhotoInfo, error) {
	photos, err := scanner.ScanDirectory(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list the photos: %w", err)
	}
	stored, err := a.store.PhotoInfosBelow(dir)
	if err != nil {
		return nil, nil, err
	}
	return photos, stored, nil
}

// sameContent reports whether s was read from the file that p is now. The scanner puts
// the date of the file into TakenAt.
func sameContent(s storage.PhotoInfo, p *model.Photo) bool {
	return s.FileSize == p.Size && s.FileModified == p.TakenAt.UnixNano()
}

// replaceInfoRead ends the reading of the folder before, and remembers how to end this
// one. cancel may be nil.
func (a *App) replaceInfoRead(cancel context.CancelFunc) {
	a.infoMu.Lock()
	defer a.infoMu.Unlock()
	if a.infoCancel != nil {
		a.infoCancel()
	}
	a.infoCancel = cancel
}
