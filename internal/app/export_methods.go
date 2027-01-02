package app

import (
	"cullsnap/internal/exporting"
	"cullsnap/internal/model"
)

func (a *App) exportingDeps() exporting.Deps {
	return exporting.Deps{
		Store:   a.store,
		Ratings: a.ratings,
		Locks:   &a.locks,
		Jobs:    &a.jobs,
		Host:    &a.work,
	}
}

// ExportPhotos copies specified photos/videos to a destination directory inside a specific
// subfolder, with the files of their shots that the options ask for. Files that fail are
// listed in the result, and a stopped export is not an error: see exporting.Service.Export.
func (a *App) ExportPhotos(photos []model.Photo, destDir string, folderName string, options model.ExportOptions) (result model.ExportResult, err error) {
	appCtx, end, err := a.begin("export")
	if err != nil {
		return model.ExportResult{}, err
	}
	defer end(&err)
	result, err = a.exports.Export(appCtx, photos, destDir, folderName, options)
	a.exportedForRequest(result.Exported)
	return result, err
}

// EstimateExport returns how many files of each kind, and how many bytes, an export of
// these photos with these options would write. Nothing is written.
func (a *App) EstimateExport(paths []string, options model.ExportOptions) (contents model.ExportContents, err error) {
	ctx, end, err := a.begin("export estimate")
	if err != nil {
		return model.ExportContents{}, err
	}
	defer end(&err)
	return a.exports.Estimate(ctx, paths, options)
}

// GetExportPlace describes where an export would go. An empty destDir stands for the
// destination of the last export.
func (a *App) GetExportPlace(destDir, folderName string) (place exporting.Place, err error) {
	_, end, err := a.begin("export destination")
	if err != nil {
		return exporting.Place{}, err
	}
	defer end(&err)
	return a.exports.Place(destDir, folderName)
}
