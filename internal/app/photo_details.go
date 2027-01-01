package app

import (
	"cullsnap/internal/dedupe"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"cullsnap/internal/scanner"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PhotoDetails is what the inspector says about one photo. A field that could not be
// read is left empty.
type PhotoDetails struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Size   int64  `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// TakenAt is a local time such as "2026-05-01T14:03:09.25".
	TakenAt string `json:"takenAt"`
	// DateFromFile is set if the photo has no capture time and TakenAt is the date of
	// the file.
	DateFromFile bool   `json:"dateFromFile"`
	Camera       string `json:"camera"`
	Lens         string `json:"lens"`
	ISO          string `json:"iso"`
	Aperture     string `json:"aperture"`
	Shutter      string `json:"shutter"`
	// RatingFile is how the stars stand with the .xmp file beside the photo: "saved",
	// "waiting", "failed", "conflict", "unsaved", or "" if there is nothing to say.
	RatingFile string `json:"ratingFile"`
	// AI is left out for a photo that has not been analyzed.
	AI *PhotoOpinion `json:"ai,omitempty"`
}

// PhotoOpinion is what the analysis says about a photo. All scores run from 0 to 1,
// and a part that is 0 was not measured.
type PhotoOpinion struct {
	Overall     float64  `json:"overall"`
	Aesthetic   float64  `json:"aesthetic"`
	Composition float64  `json:"composition"`
	Sharpness   float64  `json:"sharpness"`
	Face        float64  `json:"face"`
	Faces       int      `json:"faces"`
	Scene       string   `json:"scene"`
	Description string   `json:"description"`
	Issues      []string `json:"issues"`
	// EyesClosed is how many faces may have their eyes closed.
	EyesClosed int `json:"eyesClosed"`
}

// GetPhotoDetails returns everything the inspector shows about one photo, so that the
// window asks once for each photo it rests on.
func (a *App) GetPhotoDetails(path string) (_ *PhotoDetails, err error) {
	_, end, err := a.begin("photo details")
	if err != nil {
		return nil, err
	}
	defer end(&err)

	// The answer says what is in the file, so only for folders that are open.
	if a.PathAllowed == nil || !a.PathAllowed(path) {
		return nil, fmt.Errorf("%s is not in a folder that is open", path)
	}
	file, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read the photo: %w", err)
	}
	details := &PhotoDetails{
		Path:   path,
		Name:   filepath.Base(path),
		Folder: filepath.Dir(path),
		Size:   file.Size(),
	}
	// A video has a size and a date, but nothing that is read from a photo.
	if !scanner.IsVideoExt(strings.ToLower(filepath.Ext(path))) {
		readPhotoMetadata(details)
	}
	if details.TakenAt == "" {
		details.TakenAt, details.DateFromFile = file.ModTime().Format("2006-01-02T15:04:05.000"), true
	}
	details.RatingFile = a.ratingFileState(path)
	details.AI, err = a.photoOpinion(path)
	if err != nil {
		return nil, err
	}
	return details, nil
}

// readPhotoMetadata adds what the file says about itself. A damaged or unusual file
// only leaves fields empty, so that the rest is still shown.
func readPhotoMetadata(details *PhotoDetails) {
	// Files are untrusted, and a parser that panics must not leave the window waiting.
	err := safely.Do("reading photo details", func() error {
		if info, err := photoInfoRead(details.Path); err != nil {
			logger.Log.Debug("app: dimensions not read", "path", details.Path, "error", err)
		} else {
			details.TakenAt, details.Width, details.Height = info.TakenAt, info.Width, info.Height
		}
		exif, err := dedupe.ExtractFullEXIF(details.Path)
		if err != nil {
			logger.Log.Debug("app: no camera details", "path", details.Path, "error", err)
			return nil
		}
		details.Camera, details.Lens, details.ISO = exif.Camera, exif.Lens, exif.ISO
		details.Aperture, details.Shutter = exif.Aperture, exif.Shutter
		return nil
	})
	if err != nil {
		logger.Log.Warn("app: could not read photo details", "path", details.Path, "error", err)
	}
}

// ratingFileState says how one photo's stars stand with its .xmp file, in the words of
// GetRatingFiles.
func (a *App) ratingFileState(path string) string {
	if !a.config().RatingsInXMP {
		return ""
	}
	r := &a.ratingFiles
	r.mu.Lock()
	_, waiting := r.waiting[path]
	r.mu.Unlock()
	if waiting {
		return "waiting"
	}
	row, known, err := a.store.GetRatingSidecar(path)
	if err != nil {
		logger.Log.Warn("app: could not load the state of a rating file", "path", path, "error", err)
		return ""
	}
	switch {
	case !known:
		return ""
	case row.Problem != "":
		return row.Problem
	}
	return "saved"
}

// photoOpinion returns what the analysis and the description model say about a photo,
// or nil if it has not been analyzed.
func (a *App) photoOpinion(path string) (*PhotoOpinion, error) {
	score, err := a.aiScore(path)
	if err != nil {
		return nil, fmt.Errorf("failed to get the AI score: %w", err)
	}
	if score == nil {
		return nil, nil
	}
	opinion := &PhotoOpinion{
		Overall:     score.OverallScore,
		Aesthetic:   score.AestheticScore,
		Composition: score.CompositionScore,
		Sharpness:   score.SharpnessScore,
		Faces:       score.FaceCount,
		Issues:      []string{},
	}
	if score.FaceCount > 0 {
		opinion.Face = score.BestFaceSharpness
		faces, err := a.store.GetFaceDetections(path)
		if err != nil {
			return nil, fmt.Errorf("failed to get the faces: %w", err)
		}
		for i := range faces {
			if eyesVerdict(faces[i].EyeBlink) == eyesMayBeClosed {
				opinion.EyesClosed++
			}
		}
	}
	described, err := a.store.GetVLMScore(path)
	if err != nil {
		return nil, fmt.Errorf("failed to get the description: %w", err)
	}
	if described != nil {
		opinion.Scene = described.SceneType
		opinion.Description = strings.TrimSpace(described.Explanation)
		opinion.Issues = descriptionIssues(described.Issues)
	}
	return opinion, nil
}

// descriptionIssues reads the list of issues, which is stored as a JSON array. Older
// rows can hold plain text.
func descriptionIssues(stored string) []string {
	var issues []string
	if err := json.Unmarshal([]byte(stored), &issues); err != nil {
		if text := strings.TrimSpace(stored); text != "" {
			return []string{text}
		}
	}
	if issues == nil {
		return []string{}
	}
	return issues
}
