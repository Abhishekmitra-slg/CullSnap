import { useCallback, useRef, useState } from 'react';
import {
    GetExportedStatus, GetRatingsForDirectory, GetRejected, GetSelections, SetPhotoFlags, SetPhotoRatings,
} from '../../wailsjs/go/app/App';
import { baseName } from '../paths';
import type { FolderLoad } from './useFolder';

/** A photo is picked, rejected or neither. */
export type Flag = 'pick' | 'reject' | 'none';

/** What the user decided about the photos. */
export interface Marks {
    picked: Set<string>;
    rejected: Set<string>;
    exported: Set<string>;
    ratings: Record<string, number>;
    /** Loads the saved marks of a folder. */
    restore: (load: FolderLoad) => Promise<void>;
    /** The folder whose saved marks are there, '' before the first. */
    loadedDir: string;
    /** Gives all the photos one flag, with one call to the backend. */
    setFlag: (paths: string[], flag: Flag) => Promise<void>;
    /** Picks all the photos, or takes the picks away if all are picked. */
    togglePick: (paths: string[]) => Promise<void>;
    setRating: (paths: string[], stars: number) => Promise<void>;
    /** Sets a star rating, or clears it if all the photos already have that one. */
    rate: (paths: string[], stars: number) => Promise<void>;
    /** Loads the ratings again, after the backend took some from .xmp files. */
    reloadRatings: (dir: string) => Promise<void>;
    /** Exported photos are no longer picked. */
    markExported: (paths: string[]) => void;
    /** Says which change could not be saved and was taken back. */
    problem: string | null;
    dismissProblem: () => void;
}

/** The saves of one value of one photo, numbered in the order they were asked for. */
interface Saves {
    latest: number;
    pending: number;
    /** The newest save that succeeded, and the newest that failed. */
    saved: number;
    failed: number;
    reason: unknown;
}

// Starts a save and returns its number.
function startSave(all: Map<string, Saves>, path: string): [Saves, number] {
    let saves = all.get(path);
    if (!saves) {
        saves = { latest: 0, pending: 0, saved: 0, failed: 0, reason: null };
        all.set(path, saves);
    }
    saves.pending++;
    return [saves, ++saves.latest];
}

// A copy of the set with the paths in it or not.
function withPaths(set: Set<string>, paths: string[], present: (path: string) => boolean): Set<string> {
    const next = new Set(set);
    for (const path of paths) {
        if (present(path)) next.add(path);
        else next.delete(path);
    }
    return next;
}

// A copy of the ratings with new ones for the paths.
function withRatings(ratings: Record<string, number>, paths: string[], stars: (path: string) => number) {
    const next = { ...ratings };
    for (const path of paths) next[path] = stars(path);
    return next;
}

/**
 * Holds the picks, rejects, exports and ratings, and saves changes to them. A
 * change shows at once, however many photos it is for. Once all saves of a photo
 * have ended and the newest one failed, that photo goes back to what was saved last. Saves are told apart by number, because
 * a later change may ask for the same value as an earlier one.
 * dir is the folder of the shown photos.
 */
export function useMarks(dir: string): Marks {
    const [picked, setPicked] = useState<Set<string>>(new Set());
    const [rejected, setRejected] = useState<Set<string>>(new Set());
    const [exported, setExported] = useState<Set<string>>(new Set());
    const [ratings, setRatings] = useState<Record<string, number>>({});
    const [loadedDir, setLoadedDir] = useState('');
    const [problem, setProblem] = useState<string | null>(null);
    // What is shown, readable at once: two keys can arrive before React has drawn.
    const pickedRef = useRef(picked);
    const rejectedRef = useRef(rejected);
    const ratingsRef = useRef(ratings);
    // What the database has, as far as known.
    const savedPickedRef = useRef(new Set<string>());
    const savedRejectedRef = useRef(new Set<string>());
    const savedRatingsRef = useRef<Record<string, number>>({});
    const flagSavesRef = useRef(new Map<string, Saves>());
    const ratingSavesRef = useRef(new Map<string, Saves>());
    // Counts loads of saved marks: after one, the screen already shows the database.
    const restoreSeqRef = useRef(0);
    // The rating saves that have not ended, and how many were ever asked for.
    const ratingWritesRef = useRef(new Set<Promise<void>>());
    const ratingChangesRef = useRef(0);

    const showPicked = useCallback((next: Set<string>) => {
        pickedRef.current = next;
        setPicked(next);
    }, []);
    const showRejected = useCallback((next: Set<string>) => {
        rejectedRef.current = next;
        setRejected(next);
    }, []);
    const showRatings = useCallback((next: Record<string, number>) => {
        ratingsRef.current = next;
        setRatings(next);
    }, []);

    const restore = async (load: FolderLoad) => {
        const exportedStatus = await GetExportedStatus(load.dir);
        if (load.isStale()) return;
        setExported(new Set(Object.keys(exportedStatus || {})));

        // Restore persisted selections from previous session
        let selections = new Set<string>();
        try {
            selections = new Set(Object.keys(await GetSelections(load.dir) || {}));
        } catch (e) {
            console.warn('[marks] failed to load selections:', e);
        }
        let rejects = new Set<string>();
        try {
            rejects = new Set(await GetRejected(load.dir) || []);
        } catch (e) {
            console.warn('[marks] failed to load rejects:', e);
        }
        if (load.isStale()) return;
        restoreSeqRef.current++;
        savedPickedRef.current = selections;
        showPicked(selections);
        savedRejectedRef.current = rejects;
        showRejected(rejects);

        let saved: Record<string, number> = {};
        try {
            saved = await GetRatingsForDirectory(load.dir) || {};
        } catch (e) {
            console.warn('[marks] failed to load ratings:', e);
        }
        if (load.isStale()) return;
        savedRatingsRef.current = saved;
        showRatings(saved);
        setLoadedDir(load.dir);
    };

    // Saves one change of one or more photos, and takes it back for those whose
    // newest save failed.
    const save = useCallback(async (
        all: Map<string, Saves>, paths: string[], what: string,
        write: () => Promise<void>, keep: (saved: string[]) => void, takeBack: (failed: string[]) => void,
    ) => {
        const started = paths.map(path => [path, ...startSave(all, path)] as const);
        const restored = restoreSeqRef.current;
        let reason: unknown;
        let ok = true;
        try {
            await write();
        } catch (e) {
            console.error(`[marks] failed to save ${what}:`, e);
            ok = false;
            reason = e;
        }
        const newer: string[] = [];
        const lost: [string, unknown][] = [];
        for (const [path, saves, seq] of started) {
            if (ok && seq > saves.saved) {
                saves.saved = seq;
                newer.push(path);
            } else if (!ok && seq > saves.failed) {
                saves.failed = seq;
                saves.reason = reason;
            }
            if (--saves.pending > 0 || saves.failed <= saves.saved) continue;
            saves.saved = saves.failed; // reported, so it counts as settled
            lost.push([path, saves.reason]);
        }
        if (newer.length > 0) keep(newer);
        if (lost.length === 0) return;
        const name = lost.length === 1 ? baseName(lost[0][0]) : `${lost.length} photos`;
        setProblem(`Could not save the ${what} of ${name}: ${lost[0][1]}`);
        if (restored === restoreSeqRef.current) takeBack(lost.map(([path]) => path));
    }, []);

    const setFlag = useCallback((paths: string[], flag: Flag) => {
        if (paths.length === 0) return Promise.resolve();
        showPicked(withPaths(pickedRef.current, paths, () => flag === 'pick'));
        showRejected(withPaths(rejectedRef.current, paths, () => flag === 'reject'));
        return save(flagSavesRef.current, paths, 'selection',
            () => SetPhotoFlags(paths, dir, flag),
            (saved) => {
                savedPickedRef.current = withPaths(savedPickedRef.current, saved, () => flag === 'pick');
                savedRejectedRef.current = withPaths(savedRejectedRef.current, saved, () => flag === 'reject');
            },
            (failed) => {
                showPicked(withPaths(pickedRef.current, failed, path => savedPickedRef.current.has(path)));
                showRejected(withPaths(rejectedRef.current, failed, path => savedRejectedRef.current.has(path)));
            });
    }, [dir, save, showPicked, showRejected]);

    const togglePick = (paths: string[]) =>
        setFlag(paths, paths.every(path => pickedRef.current.has(path)) ? 'none' : 'pick');

    const setRating = useCallback((paths: string[], stars: number) => {
        if (paths.length === 0) return Promise.resolve();
        showRatings(withRatings(ratingsRef.current, paths, () => stars));
        ratingChangesRef.current++;
        const write = save(ratingSavesRef.current, paths, 'rating',
            () => SetPhotoRatings(paths, stars),
            (saved) => { savedRatingsRef.current = withRatings(savedRatingsRef.current, saved, () => stars); },
            (failed) => showRatings(withRatings(ratingsRef.current, failed, path => savedRatingsRef.current[path] || 0)));
        ratingWritesRef.current.add(write);
        void write.finally(() => ratingWritesRef.current.delete(write));
        return write;
    }, [save, showRatings]);

    // An answer that was read before a key press must not replace it, so this
    // waits for the saves and reads again if another was asked for meanwhile.
    const reloadRatings = useCallback(async (folder: string) => {
        const restored = restoreSeqRef.current;
        for (;;) {
            await Promise.all(ratingWritesRef.current);
            const changes = ratingChangesRef.current;
            let saved: Record<string, number>;
            try {
                saved = await GetRatingsForDirectory(folder) || {};
            } catch (e) {
                console.warn('[marks] failed to load ratings again:', e);
                return;
            }
            if (restored !== restoreSeqRef.current) return;
            if (changes !== ratingChangesRef.current) continue;
            savedRatingsRef.current = saved;
            showRatings(saved);
            return;
        }
    }, [showRatings]);

    const rate = (paths: string[], stars: number) =>
        setRating(paths, paths.every(path => (ratingsRef.current[path] || 0) === stars) ? 0 : stars);

    const markExported = (paths: string[]) => {
        setExported(prev => new Set([...prev, ...paths]));
        for (const path of paths) {
            // A pick that is still being saved must not bring the export back.
            const saves = flagSavesRef.current.get(path);
            if (saves) saves.saved = ++saves.latest;
        }
        savedPickedRef.current = withPaths(savedPickedRef.current, paths, () => false);
        showPicked(withPaths(pickedRef.current, paths, () => false));
    };

    return {
        picked, rejected, exported, ratings, restore, loadedDir, setFlag, togglePick, setRating, rate, reloadRatings, markExported,
        problem, dismissProblem: () => setProblem(null),
    };
}
