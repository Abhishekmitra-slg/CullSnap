package dedupe

import (
	"context"
	"cullsnap/internal/heic"
	cullImage "cullsnap/internal/image"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/disintegration/imaging"
	"golang.org/x/sync/errgroup"
)

// Scoring weights for multi-factor quality assessment (without AI).
const (
	weightSharpness = 0.50
	weightExposure  = 0.25
	weightNoise     = 0.15
	weightContrast  = 0.10
)

// When AI face scoring is available, existing weights scale to 60%
// and the AI face score takes 40%.
const aiFaceWeight = 0.40

// Photos with fewer pixels than this share of the largest one in a group are
// smaller copies. Scores come from thumbnails, which cannot show lost resolution.
const minKeeperPixelShare = 0.9

// Two photos are compared by the average brightness (0-255) of areas of 1% of their
// width. Saving four camera JPEGs again at quality 30 to 70 changed an area by at most
// 4. Darkening a spot as wide as one area, like a closed eye, changed one by at least 14.
const (
	brightnessGridWidth  = 100
	maxRecompressionDiff = 6
)

// A recompressed copy is at most this share of the original's file size. Saved four
// camera JPEGs again: 61-65% at quality 70, 82-86% at quality 80.
const maxRecompressedSizeShare = 0.7

// AIScoreFunc returns the AI quality scores (0.0-1.0) of the photos in one group,
// by path. It gets the whole group so that all scores measure the same things.
// Photos without a score are left out.
type AIScoreFunc func(photoPaths []string) map[string]float64

// loadQualityImage loads an image for quality analysis, trying the thumbnail cache first.
func loadQualityImage(imgPath string, thumbnailDir string) (image.Image, error) {
	if raw.IsHEICExt(filepath.Ext(imgPath)) {
		return cullImage.HEICThumbnail(imgPath, thumbnailDir)
	}

	var img image.Image

	// Try cached thumbnail first (local SSD, fast)
	if thumbnailDir != "" {
		if info, statErr := os.Stat(imgPath); statErr == nil {
			thumbPath := filepath.Join(thumbnailDir, cullImage.ThumbName(imgPath, info.ModTime()))
			if thumbFile, openErr := os.Open(thumbPath); openErr == nil {
				if decoded, decErr := jpeg.Decode(thumbFile); decErr == nil {
					img = decoded
				}
				_ = thumbFile.Close()
			}
		}
	}

	// Fallback: read original file (RAW/JPEG)
	if img == nil {
		ext := strings.ToLower(filepath.Ext(imgPath))

		if raw.IsRAWExt(ext) {
			previewBytes, extractErr := raw.ExtractPreview(imgPath)
			if extractErr != nil {
				return nil, fmt.Errorf("RAW preview extraction failed: %w", extractErr)
			}
			decoded, decErr := cullImage.DecodeRAWThumbnail(previewBytes)
			if decErr != nil {
				return nil, fmt.Errorf("failed to decode RAW preview: %w", decErr)
			}
			img = decoded
		} else {
			// As in the thumbnail cache, so that the scores of a group compare alike.
			thumb, thumbErr := cullImage.GetThumbnail(imgPath)
			if thumbErr != nil {
				return nil, fmt.Errorf("failed to decode image: %w", thumbErr)
			}
			img = thumb
		}
	}

	return img, nil
}

// pixelCount returns the resolution of a photo, read from the file header, or 0 if
// it is unknown. A photo with a RAW file counts as larger than any other, because
// the RAW is the original and no JPEG can replace it.
func pixelCount(photo *PhotoInfo) int {
	for _, path := range photo.Files() {
		if raw.IsRAWExt(strings.ToLower(filepath.Ext(path))) {
			return math.MaxInt
		}
	}
	if isHEIC(photo.Path) {
		pixels, err := heic.PixelCount(photo.Path)
		if err != nil {
			// A HEIC normally comes straight from a camera, so only a RAW replaces it.
			if logger.Log != nil {
				logger.Log.Debug("quality: HEIC size unknown, treating it as an original", "path", photo.Path, "error", err)
			}
			return math.MaxInt / 2
		}
		return pixels
	}
	file, err := os.Open(photo.Path)
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()

	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		if logger.Log != nil {
			logger.Log.Debug("quality: image size unknown", "path", photo.Path, "error", err)
		}
		return 0
	}
	return cfg.Width * cfg.Height
}

// isConvertedCopy reports whether a is the same shot as the HEIC b, saved in another
// format with the same resolution. Phones and cameras write the HEIC and convert it
// for programs that cannot read it, which loses quality, colors and depth data. Shots
// with a RAW are never converted copies.
func isConvertedCopy(a, b *photoScores) bool {
	return a.pixels == b.pixels && a.pixels != math.MaxInt && b.isHEIC && !a.isHEIC && looksIdentical(a, b)
}

// isHEIC reports whether a photo is a HEIC by name and content. A JPEG can be named
// .heic, and the content of a CR3 starts like that of a HEIC.
func isHEIC(path string) bool {
	return raw.IsHEICExt(filepath.Ext(path)) && heic.IsHEIF(path)
}

// brightnessGrid reduces a photo to the average brightness of small areas. A photo that
// is not a cached thumbnail is first scaled like one. Otherwise the areas of two files
// would not line up, and edges in the picture would look like differences.
func brightnessGrid(img image.Image) *image.NRGBA {
	thumb := imaging.Resize(img, 300, 0, imaging.Box)
	return imaging.Grayscale(imaging.Resize(thumb, brightnessGridWidth, 0, imaging.Box))
}

// isRecompressedCopy reports whether a shows the same shot as b, saved again in the
// same format and resolution but with less data. Compression noise can even raise
// the sharpness score of such a copy, so scores must not decide between the two.
// Burst shots usually differ in some area or have files of about the same size. If
// neither is the case, for example when only the eyes of a very small face differ, the
// larger file is kept. RAW files are never copies of each other.
func isRecompressedCopy(a, b *photoScores) bool {
	if a.pixels != b.pixels || a.pixels == math.MaxInt || a.isHEIC != b.isHEIC ||
		float64(a.fileSize) > maxRecompressedSizeShare*float64(b.fileSize) ||
		!strings.EqualFold(filepath.Ext(a.photo.Path), filepath.Ext(b.photo.Path)) {
		return false
	}
	return looksIdentical(a, b)
}

// looksIdentical reports whether two files show the same shot, not just a similar one.
func looksIdentical(a, b *photoScores) bool {
	if a.grid.Bounds() != b.grid.Bounds() {
		return false
	}
	for i := 0; i < len(a.grid.Pix); i += 4 {
		if math.Abs(float64(a.grid.Pix[i])-float64(b.grid.Pix[i])) > maxRecompressionDiff {
			return false
		}
	}
	return true
}

// computeSharpness computes Laplacian variance on a pre-loaded, resized image.
func computeSharpness(thumb image.Image) (float64, error) {
	// Gaussian pre-blur to suppress noise (Laplacian of Gaussian approach)
	blurred := imaging.Blur(thumb, 1.0)

	// Grayscale conversion via imaging library
	grayImg := imaging.Grayscale(blurred)

	bounds := grayImg.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Ensure the image isn't too small for a 3x3 kernel
	if width < 3 || height < 3 {
		return 0, fmt.Errorf("image too small for laplacian kernel")
	}

	// Apply 3x3 Laplacian Kernel:
	// [ 0  1  0 ]
	// [ 1 -4  1 ]
	// [ 0  1  0 ]
	laplacian := make([]float64, 0, (width-2)*(height-2))
	var sum float64

	for y := 1; y < height-1; y++ {
		for x := 1; x < width-1; x++ {
			valT := colorToLuminance(grayImg.At(x, y-1))
			valB := colorToLuminance(grayImg.At(x, y+1))
			valL := colorToLuminance(grayImg.At(x-1, y))
			valR := colorToLuminance(grayImg.At(x+1, y))
			valC := colorToLuminance(grayImg.At(x, y))

			lVal := valT + valB + valL + valR - (4 * valC)

			laplacian = append(laplacian, lVal)
			sum += lVal
		}
	}

	pixelCount := float64(len(laplacian))
	mean := sum / pixelCount

	var sqDiffSum float64
	for _, lVal := range laplacian {
		diff := lVal - mean
		sqDiffSum += diff * diff
	}

	return sqDiffSum / pixelCount, nil
}

// CalculateLaplacianVariance computes the variance of the laplacian for an image.
// High variance = sharp edges (in-focus). Low variance = smooth (blurry).
// A common pure-Go implementation of OpenCV's Laplacian Variance.
func CalculateLaplacianVariance(imgPath string, thumbnailDir string) (float64, error) {
	img, err := loadQualityImage(imgPath, thumbnailDir)
	if err != nil {
		return 0, err
	}

	thumb := imaging.Resize(img, 300, 0, imaging.NearestNeighbor)
	return computeSharpness(thumb)
}

// Extract luminance from any color quickly
func colorToLuminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	// Convert from 16-bit alpha-premultiplied scalar to 8-bit (0-255)
	// Weighted luminance: 0.299*R + 0.587*G + 0.114*B
	luminance := (0.299 * float64(r>>8)) + (0.587 * float64(g>>8)) + (0.114 * float64(b>>8))
	return luminance
}

// photoScores holds raw quality metrics for a single photo in a group.
type photoScores struct {
	photo         *PhotoInfo
	pixels        int
	isHEIC        bool
	fileSize      int64
	grid          *image.NRGBA
	sharpness     float64
	exposure      float64
	noise         float64
	contrast      float64
	meanLuminance float64
	metrics       ImageMetrics
	aiScore       float64 // AI quality score (0-1), 0 if unavailable
	hasAIScore    bool    // whether an AI score was found
}

// normalizeMinMax applies min-max normalization to a slice of values.
// If all values are equal, returns 0.5 for each.
func normalizeMinMax(values []float64) []float64 {
	if len(values) == 0 {
		return nil
	}

	minVal := values[0]
	maxVal := values[0]
	for _, v := range values[1:] {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}

	result := make([]float64, len(values))
	rang := maxVal - minVal
	if rang == 0 {
		for i := range result {
			result[i] = 0.5
		}
		return result
	}

	for i, v := range values {
		result[i] = (v - minVal) / rang
	}
	return result
}

// keepClaim is something that can be said about a photo: how well it does in one
// measure, from 0 to 1, and how much that measure counts.
type keepClaim struct {
	words  string
	value  float64
	weight float64
}

// keepCandidate is a photo that could be kept, with its score.
type keepCandidate struct {
	score    *photoScores
	weighted float64
	claims   []keepClaim
}

// bestOverall is said of a kept photo that leads in no single measure.
const bestOverall = "Best overall"

// keepReason says why best is kept. It only claims a measure in which no other
// photo that could be kept does better, and takes the one that put best furthest
// ahead of the runner-up.
func keepReason(scores []*photoScores, eligible []keepCandidate, best *photoScores, photos int) string {
	// A photo that could not be measured leaves nothing to compare with.
	if len(scores) < photos {
		return bestOverall
	}
	var winner, second *keepCandidate
	for i := range eligible {
		c := &eligible[i]
		switch {
		case c.score == best:
			winner = c
		case second == nil || c.weighted > second.weighted:
			second = c
		}
	}
	if winner == nil {
		return bestOverall
	}
	if second == nil {
		// The others are smaller, recompressed or converted copies of it.
		smaller := !slices.ContainsFunc(scores, func(s *photoScores) bool { return s != best && s.pixels >= best.pixels })
		switch {
		case smaller && best.pixels == math.MaxInt:
			return "Has the RAW"
		case smaller:
			return "Full size"
		default:
			return "Original file"
		}
	}
	reason, lead := bestOverall, 0.0
	for k, claim := range winner.claims {
		leads := !slices.ContainsFunc(eligible, func(c keepCandidate) bool {
			return k < len(c.claims) && c.claims[k].value > claim.value
		})
		if k >= len(second.claims) || !leads {
			continue
		}
		if ahead := claim.weight * (claim.value - second.claims[k].value); ahead > lead {
			reason, lead = claim.words, ahead
		}
	}
	return reason
}

// FindBestPhotos selects the best photo in each duplicate group using
// multi-factor quality scoring: sharpness, exposure, noise, and contrast.
// If aiScoreFn is non-nil and returns a score for a photo, that score
// is blended at 40% weight (existing factors scale to 60%).
func FindBestPhotos(ctx context.Context, groups []*DuplicateGroup, thumbnailDir string, progressCallback func(current, total int, message string), aiScoreFn AIScoreFunc) error {
	totalGroups := len(groups)
	var processedCount int32

	eg := new(errgroup.Group)
	eg.SetLimit(runtime.NumCPU())

	for _, group := range groups {
		group := group

		if len(group.Photos) <= 1 {
			if len(group.Photos) == 1 {
				group.Photos[0].IsUnique = true
			}
			count := atomic.AddInt32(&processedCount, 1)
			if progressCallback != nil {
				progressCallback(int(count), totalGroups, "Selecting best quality photos...")
			}
			continue
		}

		eg.Go(func() error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			// Collect raw scores for each photo in the group.
			var scores []*photoScores

			for _, photo := range group.Photos {
				if photo.Hash == nil {
					continue
				}

				img, err := loadQualityImage(photo.Path, thumbnailDir)
				if err != nil {
					if logger.Log != nil {
						logger.Log.Debug("quality: skipping photo, load failed", "path", photo.Path, "error", err)
					}
					continue
				}

				thumb := imaging.Resize(img, 300, 0, imaging.NearestNeighbor)

				sharpness, err := computeSharpness(thumb)
				if err != nil {
					if logger.Log != nil {
						logger.Log.Debug("quality: skipping photo, sharpness failed", "path", photo.Path, "error", err)
					}
					continue
				}

				metrics := ComputeHistogramMetrics(thumb)
				noise := EstimateNoise(thumb)

				ps := &photoScores{
					photo:         photo,
					sharpness:     sharpness,
					noise:         noise,
					contrast:      metrics.RMSContrast,
					meanLuminance: metrics.MeanLuminance,
					metrics:       metrics,
					pixels:        pixelCount(photo),
					isHEIC:        isHEIC(photo.Path),
					grid:          brightnessGrid(img),
				}
				if info, statErr := os.Stat(photo.Path); statErr == nil {
					ps.fileSize = info.Size()
				}

				scores = append(scores, ps)
			}

			if aiScoreFn != nil {
				paths := make([]string, len(scores))
				for i, s := range scores {
					paths[i] = s.photo.Path
				}
				aiScores := aiScoreFn(paths)
				for _, s := range scores {
					s.aiScore, s.hasAIScore = aiScores[s.photo.Path]
				}
			}

			// Compute group median luminance for exposure scoring.
			if len(scores) > 0 {
				sortedLum := make([]float64, len(scores))
				for i, s := range scores {
					sortedLum[i] = s.meanLuminance
				}
				sort.Float64s(sortedLum)
				medianLum := sortedLum[len(sortedLum)/2]

				// Compute exposure scores using the group median.
				for i := range scores {
					scores[i].exposure = ExposureScore(scores[i].metrics, medianLum)
				}
			}

			// Select best photo using normalized weighted scoring.
			var bestPhoto *PhotoInfo
			if len(scores) > 0 {
				rawSharpness := make([]float64, len(scores))
				rawExposure := make([]float64, len(scores))
				rawNoise := make([]float64, len(scores))
				rawContrast := make([]float64, len(scores))
				for i, s := range scores {
					rawSharpness[i] = s.sharpness
					rawExposure[i] = s.exposure
					rawNoise[i] = s.noise
					rawContrast[i] = s.contrast
				}

				normSharpness := normalizeMinMax(rawSharpness)
				normExposure := normalizeMinMax(rawExposure)
				normNoise := normalizeMinMax(rawNoise)
				normContrast := normalizeMinMax(rawContrast)

				// Check if any photo in this group has an AI score.
				groupHasAI := false
				for _, s := range scores {
					if s.hasAIScore {
						groupHasAI = true
						break
					}
				}

				maxPixels := 0
				for i := range scores {
					maxPixels = max(maxPixels, scores[i].pixels)
				}

				bestIdx := 0
				bestScore := math.Inf(-1)
				var eligible []keepCandidate
				for i := range scores {
					if px := scores[i].pixels; float64(px) < minKeeperPixelShare*float64(maxPixels) {
						if logger.Log != nil {
							logger.Log.Debug("quality: not keeping a smaller copy", "path", scores[i].photo.Path, "pixels", px, "largest", maxPixels)
						}
						continue
					}
					if slices.ContainsFunc(scores, func(other *photoScores) bool { return isRecompressedCopy(scores[i], other) }) {
						if logger.Log != nil {
							logger.Log.Debug("quality: not keeping a recompressed copy", "path", scores[i].photo.Path)
						}
						continue
					}
					if slices.ContainsFunc(scores, func(other *photoScores) bool { return isConvertedCopy(scores[i], other) }) {
						if logger.Log != nil {
							logger.Log.Debug("quality: not keeping a converted copy of a HEIC", "path", scores[i].photo.Path)
						}
						continue
					}
					// Lower noise is better, so invert.
					invertedNoise := 1.0 - normNoise[i]
					baseWeighted := weightSharpness*normSharpness[i] +
						weightExposure*normExposure[i] +
						weightNoise*invertedNoise +
						weightContrast*normContrast[i]

					var weighted float64
					if groupHasAI && scores[i].hasAIScore {
						// Blend: 60% existing quality + 40% AI score.
						weighted = baseWeighted*(1.0-aiFaceWeight) + scores[i].aiScore*aiFaceWeight
					} else {
						weighted = baseWeighted
					}

					if logger.Log != nil {
						logger.Log.Debug("quality: photo score",
							"path", scores[i].photo.Path,
							"sharpness", normSharpness[i],
							"exposure", normExposure[i],
							"noise", invertedNoise,
							"contrast", normContrast[i],
							"aiScore", scores[i].aiScore,
							"hasAI", scores[i].hasAIScore,
							"weighted", weighted,
						)
					}

					claims := []keepClaim{
						{"Sharpest", normSharpness[i], weightSharpness},
						{"Best exposure", normExposure[i], weightExposure},
						{"Least noise", invertedNoise, weightNoise},
						{"Most contrast", normContrast[i], weightContrast},
					}
					if groupHasAI && scores[i].hasAIScore {
						for c := range claims {
							claims[c].weight *= 1.0 - aiFaceWeight
						}
						claims = append(claims, keepClaim{"Highest AI score", scores[i].aiScore, aiFaceWeight})
					}
					eligible = append(eligible, keepCandidate{score: scores[i], weighted: weighted, claims: claims})

					if weighted > bestScore {
						bestScore = weighted
						bestIdx = i
					}
				}
				bestPhoto = scores[bestIdx].photo
				bestPhoto.KeepReason = keepReason(scores, eligible, scores[bestIdx], len(group.Photos))
			}

			for _, photo := range group.Photos {
				photo.IsUnique = photo == bestPhoto && bestPhoto != nil
				if photo != bestPhoto {
					photo.KeepReason = ""
				}
			}

			if bestPhoto == nil && len(group.Photos) > 0 {
				group.Photos[0].IsUnique = true
				for i := 1; i < len(group.Photos); i++ {
					group.Photos[i].IsUnique = false
				}
			}

			count := atomic.AddInt32(&processedCount, 1)
			if progressCallback != nil {
				progressCallback(int(count), totalGroups, "Selecting best quality photos...")
			}
			return nil
		})
	}

	return eg.Wait()
}
