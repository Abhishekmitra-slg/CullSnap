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
    /** Exported photos are no longer picked. */
    markExported: (paths: string[]) => void;
    /** Says which change could not be saved and was taken back. */
    problem: string | null;
    dismissProblem: () => void;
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
 * at once. If it can't be saved, only that photo goes back to what was saved last.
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

    const showPicked = useCallback((next: Set<string>) => {
        pickedRef.current = next;
        setPicked(next);
    }, []);
    const showRatings = useCallback((next: Record<string, number>) => {
        ratingsRef.current = next;
        setRatings(next);
    }, []);

    const restore = async (load: FolderLoad) => {
        setProblem(null);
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

    const togglePick = async (path: string) => {
        const isPicked = !pickedRef.current.has(path);
        showPicked(withPath(pickedRef.current, path, isPicked));
        try {
            await ToggleSelection(path, dir, isPicked);
            savedPickedRef.current = withPath(savedPickedRef.current, path, isPicked);
        } catch (e) {
            console.error('[marks] failed to save selection:', e);
            setProblem(`Could not save the selection of ${baseName(path)}: ${e}`);
            // A newer change of this photo stands on its own.
            if (pickedRef.current.has(path) === isPicked) {
                showPicked(withPath(pickedRef.current, path, savedPickedRef.current.has(path)));
            }
        }
    };

    const setRating = useCallback(async (path: string, stars: number) => {
        showRatings({ ...ratingsRef.current, [path]: stars });
        try {
            await SetPhotoRating(path, stars);
            savedRatingsRef.current = { ...savedRatingsRef.current, [path]: stars };
        } catch (e) {
            console.error('[marks] failed to save rating:', e);
            setProblem(`Could not save the rating of ${baseName(path)}: ${e}`);
            if (ratingsRef.current[path] === stars) {
                showRatings({ ...ratingsRef.current, [path]: savedRatingsRef.current[path] || 0 });
            }
        }
    }, [showRatings]);

    const rate = (path: string, stars: number) =>
        setRating(path, (ratingsRef.current[path] || 0) === stars ? 0 : stars);

    const markExported = (paths: string[]) => {
        setExported(prev => new Set([...prev, ...paths]));
        let next = pickedRef.current;
        for (const path of paths) {
            next = withPath(next, path, false);
            savedPickedRef.current = withPath(savedPickedRef.current, path, false);
        }
        showPicked(next);
    };

    return {
        picked, exported, ratings, restore, togglePick, setRating, rate, markExported,
        problem, dismissProblem: () => setProblem(null),
    };
}
