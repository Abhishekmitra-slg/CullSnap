package analysis

import (
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/scoring"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	stdruntime "runtime"
	"slices"
	"sync/atomic"
)

// needsAnalysis reports whether a photo has no score yet, was changed since, or was
// analysed before a model was added or replaced.
func (r *Runner) needsAnalysis(photoPath string) bool {
	existing, err := r.store.GetAIScore(photoPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to load AI score", "path", photoPath, "error", err)
	}
	if existing == nil || existing.Provider == "" { // empty after MarkAIDataOutdated
		return true
	}
	if !r.pipeline.UpToDate(existing.Provider) {
		logger.Log.Debug("analysis: analysing again with new models", "path", photoPath, "before", existing.Provider)
		return true
	}
	if AnalyzedSideways(photoPath, existing.Provider) {
		logger.Log.Debug("analysis: analysing a turned photo again", "path", photoPath)
		return true
	}
	info, err := os.Stat(photoPath)
	return err != nil || FileChanged(existing, info)
}

// scoreAndSavePhoto analyses a single photo and tells the frontend about it. It
// returns false if that failed.
func (r *Runner) scoreAndSavePhoto(
	ctx context.Context,
	by trace.By,
	photoPath string,
	scored, totalFaces *int64,
) bool {
	faceCount, err := r.analyzePhoto(ctx, by, photoPath)
	if err != nil {
		logger.Log.Warn("analysis: failed to analyse photo", "path", photoPath, "error", err)
		return false
	}
	atomic.AddInt64(scored, 1)
	atomic.AddInt64(totalFaces, int64(faceCount))
	r.descriptions.EmitScored(photoPath)
	return true
}

// scoringFailure returns what to tell the user about photos that could not be
// analysed, or "" if there are none. stop is true if nothing in the folder has a
// result, so that the run does not end as if it had worked.
func scoringFailure(failed, scored, skipped int) (message string, stop bool) {
	if failed == 0 {
		return "", false
	}
	const rest = "could not be analyzed. The next analysis tries again. The log has the details"
	if scored == 0 && skipped == 0 {
		return "The photos " + rest, true
	}
	if failed == 1 {
		return "1 photo " + rest, false
	}
	return fmt.Sprintf("%d photos %s", failed, rest), false
}

// analyzePhoto scores a photo, stores the result and returns the number of faces.
// On an error, the earlier result stays and the photo is analysed again next time.
func (r *Runner) analyzePhoto(ctx context.Context, by trace.By, photoPath string) (int, error) {
	// Before reading, so that a change in the meantime is noticed the next time.
	info, err := os.Stat(photoPath)
	if err != nil {
		return 0, fmt.Errorf("look up photo: %w", err)
	}
	img, detail, err := r.loadPhotoForScoring(ctx, photoPath)
	if err != nil {
		return 0, fmt.Errorf("read photo: %w", err)
	}
	cs, err := r.pipeline.ExecuteWithDetail(ctx, img, detail)
	if err != nil {
		return 0, fmt.Errorf("run models: %w", err)
	}

	earlier, err := r.dropOutdatedDescription(by, photoPath, info)
	if err != nil {
		return 0, err
	}
	replaced := earlier != nil && FileChanged(earlier, info)
	sideways := earlier != nil && AnalyzedSideways(photoPath, earlier.Provider)

	// The score comes last, because it marks the photo as analysed.
	kept, err := r.saveFaces(by, photoPath, cs, replaced, sideways)
	if err != nil {
		return 0, err
	}
	// Faces kept from a sideways reading stay unmarked, so that the photo is
	// analyzed again once it can be done properly.
	provider := cs.Provider
	if raw.IsTurned(photoPath) && (!sideways || !kept) {
		provider += UprightMark
	}
	if sideways && !kept {
		logger.Log.Debug("analysis: dropping the description of a sideways reading", "path", photoPath)
		if err := r.store.DeleteVLMDataForPhoto(by, photoPath, trace.WhyOutdated); err != nil {
			return 0, err
		}
	}
	if err := r.store.SaveAIScore(by, &storage.AIScore{
		PhotoPath:         photoPath,
		OverallScore:      cs.OverallScore(r.pipeline.Weights()),
		FaceCount:         cs.FaceCount,
		Provider:          provider,
		AestheticScore:    cs.AestheticScore,
		SharpnessScore:    cs.SharpnessScore,
		BestFaceSharpness: cs.BestFaceSharp,
		FileSize:          info.Size(),
		FileModified:      info.ModTime().UnixNano(),
	}); err != nil {
		return 0, err
	}
	return len(cs.Faces), nil
}

// dropOutdatedDescription deletes the description of a photo that was changed
// since its row was stored, and returns that row, or nil.
func (r *Runner) dropOutdatedDescription(by trace.By, photoPath string, info os.FileInfo) (*storage.AIScore, error) {
	earlier, err := r.store.GetAIScore(photoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load the earlier score: %w", err)
	}
	if earlier != nil && FileChanged(earlier, info) {
		logger.Log.Debug("analysis: photo changed, dropping its description", "path", photoPath)
		if err := r.store.DeleteVLMDataForPhoto(by, photoPath, trace.WhyFileChanged); err != nil {
			return nil, fmt.Errorf("failed to drop the outdated description: %w", err)
		}
	}
	return earlier, nil
}

// saveFaces replaces the stored faces of a photo with those just found. On an error,
// the earlier faces are still there. replaced means that the file was changed since
// they were found, so that someone else can be at the same place now. sideways means
// that they were found before the photo was turned upright, so that their places say
// nothing and only their looks can. kept reports that the earlier faces were left.
func (r *Runner) saveFaces(by trace.By, photoPath string, cs *scoring.CompositeScore, replaced, sideways bool) (kept bool, err error) {
	previous, err := r.store.GetFaceDetections(photoPath)
	if err != nil {
		return false, fmt.Errorf("load earlier faces: %w", err)
	}
	if !cs.Recognition && !replaced && slices.ContainsFunc(previous, func(face storage.FaceDetection) bool {
		return len(face.Embedding) > 0
	}) {
		// The new faces cannot be grouped. The photo is analysed again once the
		// recognition model is back, so until then the people stay as they are.
		logger.Log.Debug("analysis: keeping earlier faces without face recognition", "path", photoPath)
		return true, nil
	}

	faces := make([]storage.FaceDetection, 0, len(cs.Faces))
	for i, face := range cs.Faces {
		// Only assign sharpness to the best face; others get 0.
		eyeSharp := 0.0
		if i == cs.BestFaceIdx {
			eyeSharp = cs.BestFaceSharp
		}
		var embedding []float32
		if i < len(cs.Embeddings) {
			embedding = cs.Embeddings[i]
		}
		var person *int64
		switch {
		case sideways:
			person = MostSimilarPerson(embedding, previous)
		case replaced:
			person = EarlierPerson(face.BoundingBox, SimilarFaces(embedding, previous))
		default:
			person = EarlierPerson(face.BoundingBox, previous)
		}
		det := storage.FaceDetection{
			PhotoPath:    photoPath,
			ClusterID:    person,
			BboxX:        face.BoundingBox.Min.X,
			BboxY:        face.BoundingBox.Min.Y,
			BboxW:        face.BoundingBox.Dx(),
			BboxH:        face.BoundingBox.Dy(),
			Confidence:   face.Confidence,
			EyeSharpness: eyeSharp,
			EyeBlink:     storage.EyeBlinkNotChecked,
		}
		if i < len(cs.EyeBlink) {
			det.EyeBlink = cs.EyeBlink[i] // EyesNotJudged is EyeBlinkNotJudged
		}
		// Attach embedding if available.
		if len(embedding) > 0 {
			det.Embedding = float32SliceToBytes(embedding)
		}
		faces = append(faces, det)
	}
	if err := r.store.ReplaceFaceDetections(by, photoPath, faces, ClosedEyes(faces)); err != nil {
		return false, fmt.Errorf("replace faces: %w", err)
	}
	logger.Log.Debug("analysis: saved faces", "path", photoPath, "count", len(faces))
	return false, nil
}

// ── Helpers ─────────────────────────────────────────────────────────────────

// workerCount returns the number of worker goroutines for the scoring pool.
// Uses NumCPU/2 clamped to [1, 8].
func workerCount() int {
	n := maxInt(1, stdruntime.NumCPU()/2)
	return minInt(n, 8)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// float32SliceToBytes converts a []float32 to []byte using little-endian encoding.
func float32SliceToBytes(fs []float32) []byte {
	buf := make([]byte, len(fs)*4)
	for i, f := range fs {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}
