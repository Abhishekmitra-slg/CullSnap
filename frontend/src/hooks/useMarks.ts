import { useCallback, useRef, useState } from 'react';
import {
    GetExportedStatus, GetRatingsForDirectory, GetSelections, SetPhotoRating, ToggleSelection,
} from '../../wailsjs/go/app/App';
import { baseName } from '../paths';
import type { FolderLoad } from './useFolder';

/** What the user decided about the photos. */
export interface Marks {
    picked: Set<string>;
    exported: Set<string>;
    ratings: Record<string, number>;
    /** Loads the saved marks of a folder. */
    restore: (load: FolderLoad) => Promise<void>;
    togglePick: (path: string) => Promise<void>;
    setRating: (path: string, stars: number) => Promise<void>;
    /** Sets a star rating, or clears it if the photo already has that one. */
    rate: (path: string, stars: number) => Promise<void>;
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

// A copy of the set with the path in it or not.
function withPath(set: Set<string>, path: string, present: boolean): Set<string> {
    const next = new Set(set);
    if (present) next.add(path);
    else next.delete(path);
    return next;
}

/**
 * Holds the picks, exports and ratings, and saves changes to them. A change shows
 * at once. Once all saves of a photo have ended and the newest one failed, that
 * photo goes back to what was saved last. Saves are told apart by number, because
 * a later change may ask for the same value as an earlier one.
 * dir is the folder of the shown photos.
 */
export function useMarks(dir: string): Marks {
    const [picked, setPicked] = useState<Set<string>>(new Set());
    const [exported, setExported] = useState<Set<string>>(new Set());
    const [ratings, setRatings] = useState<Record<string, number>>({});
    const [problem, setProblem] = useState<string | null>(null);
    // What is shown, readable at once: two keys can arrive before React has drawn.
    const pickedRef = useRef(picked);
    const ratingsRef = useRef(ratings);
    // What the database has, as far as known.
    const savedPickedRef = useRef(new Set<string>());
    const savedRatingsRef = useRef<Record<string, number>>({});
    const pickSavesRef = useRef(new Map<string, Saves>());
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
        if (load.isStale()) return;
        restoreSeqRef.current++;
        savedPickedRef.current = selections;
        showPicked(selections);

        let saved: Record<string, number> = {};
        try {
            saved = await GetRatingsForDirectory(load.dir) || {};
        } catch (e) {
            console.warn('[marks] failed to load ratings:', e);
        }
        if (load.isStale()) return;
        savedRatingsRef.current = saved;
        showRatings(saved);
    };

    // Saves one change of one photo, and takes it back if it was the newest and failed.
    const save = useCallback(async (
        all: Map<string, Saves>, path: string, what: string,
        write: () => Promise<void>, keep: () => void, takeBack: () => void,
    ) => {
        const [saves, seq] = startSave(all, path);
        const restored = restoreSeqRef.current;
        try {
            await write();
            if (seq > saves.saved) {
                saves.saved = seq;
                keep();
            }
        } catch (e) {
            console.error(`[marks] failed to save ${what}:`, e);
            if (seq > saves.failed) {
                saves.failed = seq;
                saves.reason = e;
            }
        }
        if (--saves.pending > 0 || saves.failed <= saves.saved) return;
        saves.saved = saves.failed; // reported, so it counts as settled
        setProblem(`Could not save the ${what} of ${baseName(path)}: ${saves.reason}`);
        if (restored === restoreSeqRef.current) takeBack();
    }, []);

    const togglePick = (path: string) => {
        const isPicked = !pickedRef.current.has(path);
        showPicked(withPath(pickedRef.current, path, isPicked));
        return save(pickSavesRef.current, path, 'selection',
            () => ToggleSelection(path, dir, isPicked),
            () => { savedPickedRef.current = withPath(savedPickedRef.current, path, isPicked); },
            () => showPicked(withPath(pickedRef.current, path, savedPickedRef.current.has(path))));
    };

    const setRating = useCallback((path: string, stars: number) => {
        showRatings({ ...ratingsRef.current, [path]: stars });
        ratingChangesRef.current++;
        const write = save(ratingSavesRef.current, path, 'rating',
            () => SetPhotoRating(path, stars),
            () => { savedRatingsRef.current = { ...savedRatingsRef.current, [path]: stars }; },
            () => showRatings({ ...ratingsRef.current, [path]: savedRatingsRef.current[path] || 0 }));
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

    const rate = (path: string, stars: number) =>
        setRating(path, (ratingsRef.current[path] || 0) === stars ? 0 : stars);

    const markExported = (paths: string[]) => {
        setExported(prev => new Set([...prev, ...paths]));
        let next = pickedRef.current;
        for (const path of paths) {
            next = withPath(next, path, false);
            // A pick that is still being saved must not bring the export back.
            const saves = pickSavesRef.current.get(path);
            if (saves) saves.saved = ++saves.latest;
            savedPickedRef.current = withPath(savedPickedRef.current, path, false);
        }
        showPicked(next);
    };

    return {
        picked, exported, ratings, restore, togglePick, setRating, rate, reloadRatings, markExported,
        problem, dismissProblem: () => setProblem(null),
    };
}
