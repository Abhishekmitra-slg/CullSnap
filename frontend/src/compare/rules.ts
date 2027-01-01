// The rules of Compare that need no window: which photos it shows and what
// "this one wins" does to the others.

import type { app, model } from '../../wailsjs/go/models';
import type { MovePlan } from '../hooks/useDuplicates';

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

/** One group of similar shots as Compare shows it. */
export interface ReviewGroup {
    /** The shown photo of each shot. */
    paths: string[];
    /** Which of them are meant to stay. */
    kept: ReadonlySet<string>;
    /** Why the search would keep a photo, for the one it suggests. */
    suggested: ReadonlyMap<string, string>;
    /** The shots, in the order of paths. */
    shots: app.SimilarShot[];
}

/** The stored groups with at least two shots among the photos that are present. */
export function reviewGroups(stored: app.SimilarGroup[], present: model.Photo[]): ReviewGroup[] {
    const here = new Set(present.map(p => p.Path));
    return stored.flatMap(group => {
        const found = group.shots.flatMap(shot => {
            const file = shot.files.find(f => here.has(f.Path));
            return file ? [{ path: file.Path, shot }] : [];
        });
        if (found.length < 2) return [];
        return [{
            paths: found.map(f => f.path),
            kept: new Set(found.filter(f => f.shot.keep).map(f => f.path)),
            suggested: new Map(found.filter(f => f.shot.reason).map(f => [f.path, f.shot.reason])),
            shots: found.map(f => f.shot),
        }];
    });
}

/**
 * What "Move similar shots" takes: every shot that is not meant to stay and has
 * neither a pick, stars nor a reject. Rejects go their own way, with the other rejects.
 * A group where nothing would stay gives nothing, or moving its rejects later
 * would empty it.
 */
export function planMoves(
    groups: ReviewGroup[], marks: Pick<Marked, 'picked' | 'rejected' | 'ratings'>, photos: model.Photo[],
): { plan: MovePlan[]; rejected: number } {
    // The confirmation needs the thumbnails, which the stored groups don't carry.
    const byPath = new Map(photos.map(p => [p.Path, p]));
    const pictured = (shot: app.SimilarShot) =>
        ({ files: shot.files.map(f => byPath.get(f.Path) ?? f), sidecars: shot.sidecars });
    const plan: MovePlan[] = [];
    let rejected = 0;
    for (const { shots } of groups) {
        const move: app.DuplicateShot[] = [];
        const stays: app.DuplicateShot[] = [];
        for (const shot of shots) {
            const marked = (set: ReadonlySet<string>) => shot.files.some(f => set.has(f.Path));
            if (marked(marks.rejected)) rejected++;
            else {
                // A Live Photo's video is not among the files, and can be marked on its own.
                const all = [...shot.files.map(f => f.Path), ...shot.sidecars];
                const wanted = shot.keep || all.some(path => marks.picked.has(path) || marks.ratings[path]);
                (wanted ? stays : move).push(pictured(shot) as app.DuplicateShot);
            }
        }
        if (stays.length > 0 && move.length > 0) plan.push({ stays, move });
    }
    return { plan, rejected };
}
