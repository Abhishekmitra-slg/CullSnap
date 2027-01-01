package dedupe

import (
	"context"
	"cullsnap/internal/logger"
)

// SelectKeepers picks the best photo of each group, then merges groups until no
// two kept photos are within similarityThreshold of each other.
//
// FindDuplicates compares photos with the first photo of a group, but the photo
// that is kept can be a different one. Two kept photos could therefore still look
// like duplicates, and running the feature again would move more files. Settling
// that here shows the user every move at once and makes a re-run find nothing.
func SelectKeepers(ctx context.Context, groups []*DuplicateGroup, similarityThreshold int, thumbnailDir string, progressCallback func(current, total int, message string), aiScoreFn AIScoreFunc) ([]*DuplicateGroup, error) {
	if err := FindBestPhotos(ctx, groups, thumbnailDir, progressCallback, aiScoreFn); err != nil {
		return nil, err
	}

	for {
		merged, contests, err := mergeSimilarKeepers(ctx, groups, similarityThreshold)
		if err != nil {
			return nil, err
		}
		if len(contests) == 0 {
			return groups, nil
		}
		if logger.Log != nil {
			logger.Log.Debug("dedupe: kept photos still similar, comparing again", "contests", len(contests))
		}
		// Contests share PhotoInfo pointers with merged, so this updates both.
		if err := FindBestPhotos(ctx, contests, thumbnailDir, progressCallback, aiScoreFn); err != nil {
			return nil, err
		}
		// A contest compares only the kept photos, so its winner cannot claim to
		// lead its whole new group in anything.
		for _, contest := range contests {
			if keeper := contest.Keeper(); keeper != nil {
				keeper.KeepReason = bestOverall
			}
		}
		groups = merged
	}
}

// mergeSimilarKeepers joins groups whose kept photos are similar. It returns the
// joined groups, plus one contest per join that holds only the competing keepers.
func mergeSimilarKeepers(ctx context.Context, groups []*DuplicateGroup, similarityThreshold int) (merged, contests []*DuplicateGroup, err error) {
	var candidates []*DuplicateGroup // candidates[i] holds the keepers of merged[i]
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		keeper := group.Keeper()
		target := -1
		if keeper != nil && keeper.Hash != nil {
			for i, candidate := range candidates {
				if len(candidate.Photos) == 0 || candidate.Photos[0].Hash == nil {
					continue
				}
				distance, err := keeper.Hash.Distance(candidate.Photos[0].Hash)
				if err == nil && distance <= similarityThreshold {
					target = i
					break
				}
			}
		}
		if target < 0 {
			candidate := &DuplicateGroup{}
			if keeper != nil {
				candidate.Photos = append(candidate.Photos, keeper)
			}
			candidates = append(candidates, candidate)
			merged = append(merged, &DuplicateGroup{Photos: append([]*PhotoInfo(nil), group.Photos...)})
			continue
		}
		candidates[target].Photos = append(candidates[target].Photos, keeper)
		merged[target].Photos = append(merged[target].Photos, group.Photos...)
	}
	for _, candidate := range candidates {
		if len(candidate.Photos) > 1 {
			contests = append(contests, candidate)
		}
	}
	return merged, contests, nil
}

// Keeper returns the photo of the group that stays in place, or nil if none was chosen.
func (g *DuplicateGroup) Keeper() *PhotoInfo {
	for _, p := range g.Photos {
		if p.IsUnique {
			return p
		}
	}
	return nil
}
