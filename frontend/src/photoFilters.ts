import type { model, storage } from '../wailsjs/go/models';

/** What the AI analysis found out about each photo, by path. */
export type Scores = Record<string, { score: number; faceCount: number }>;

/** Which photos the grid shows, and in which order. */
export interface PhotoFilters {
    sortByScore: boolean;
    /** From 0 to 100; 0 shows every photo, also those without a score. */
    minQuality: number;
    hasFaces: boolean;
    /** Ids of people; empty shows every photo. */
    people: number[];
}

/** Applies the filters and the order. The given list is not changed. */
export function filterPhotos(
    photos: model.Photo[], scores: Scores, people: storage.FaceCluster[], filters: PhotoFilters,
    // Given while scores still arrive, so that photos don't jump about under the pointer.
    orderScores: Scores = scores,
): model.Photo[] {
    let result = photos;
    if (filters.minQuality > 0) {
        result = result.filter(p => {
            const s = scores[p.Path];
            return s !== undefined && s.score * 100 >= filters.minQuality;
        });
    }
    if (filters.hasFaces) {
        result = result.filter(p => (scores[p.Path]?.faceCount ?? 0) > 0);
    }
    if (filters.people.length > 0) {
        const shown = new Set(people
            .filter(c => filters.people.includes(c.id))
            .flatMap(c => c.photoPaths ?? []));
        result = result.filter(p => shown.has(p.Path));
    }
    if (filters.sortByScore) {
        result = [...result].sort((a, b) => (orderScores[b.Path]?.score ?? 0) - (orderScores[a.Path]?.score ?? 0));
    }
    return result;
}
