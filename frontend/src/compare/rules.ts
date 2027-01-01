// The rules of Compare that need no window: which photos it shows and what
// "this one wins" does to the others.

import type { model } from '../../wailsjs/go/models';

/** More than this many at once are too small to judge. */
export const PLACES = 6;

/** Original files decoded at once, in pixels: about 500 MB of memory. */
const ORIGINAL_PIXELS = 120_000_000;

/**
 * The photos to compare: the selected ones if there are two or more, else the
 * group of similar shots of the current photo, else it and the next one (the one
 * before for the last). Videos are left out.
 */
export function compareWith(
    current: string, list: model.Photo[], selected: model.Photo[], group: model.Photo[],
): model.Photo[] {
    const stills = (photos: model.Photo[]) => photos.filter(p => !p.IsVideo);
    for (const photos of [stills(selected), stills(group)]) {
        if (photos.length >= 2) return photos;
    }
    const all = stills(list);
    const at = all.findIndex(p => p.Path === current);
    if (at < 0 || all.length < 2) return [];
    return at + 1 < all.length ? all.slice(at, at + 2) : all.slice(at - 1);
}

/** The photos in the places at first: up to six, with start among them. */
export function firstPlaces(candidates: string[], start: string): string[] {
    const at = Math.max(candidates.indexOf(start), 0);
    const from = Math.max(0, Math.min(at, candidates.length - PLACES));
    return candidates.slice(from, from + PLACES);
}

/** The next candidate that is in no place, in the given direction, or the one given. */
export function nextCandidate(candidates: string[], places: string[], path: string, step: 1 | -1): string {
    for (let i = candidates.indexOf(path) + step; i >= 0 && i < candidates.length; i += step) {
        if (!places.includes(candidates[i])) return candidates[i];
    }
    return path;
}

export interface Marked {
    picked: ReadonlySet<string>;
    rejected: ReadonlySet<string>;
    ratings: Record<string, number>;
}

/**
 * The photos in view that "this one wins" rejects: those without a pick, a
 * reject or a star. What the person has already judged is never undone by it.
 */
export function losers(places: string[], winner: string, marks: Marked): string[] {
    return places.filter(path => path !== winner
        && !marks.picked.has(path) && !marks.rejected.has(path) && !marks.ratings[path]);
}

/** Which panes load their original at 100%: the focused one, then others up to the limit. */
export function originalsFor(places: string[], focused: string, pixels: (path: string) => number): ReadonlySet<string> {
    const chosen = new Set<string>();
    let total = 0;
    for (const path of [focused, ...places.filter(p => p !== focused)]) {
        const size = pixels(path);
        if (chosen.size > 0 && total + size > ORIGINAL_PIXELS) continue;
        chosen.add(path);
        total += size;
    }
    return chosen;
}
