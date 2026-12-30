import { useCallback, useState } from 'react';
import {
    GetExportedStatus, GetRatingsForDirectory, GetSelections, SetPhotoRating, ToggleSelection,
} from '../../wailsjs/go/app/App';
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
}

/** Holds the picks, exports and ratings, and saves changes to them. */
export function useMarks(dir: string): Marks {
    const [picked, setPicked] = useState<Set<string>>(new Set());
    const [exported, setExported] = useState<Set<string>>(new Set());
    const [ratings, setRatings] = useState<Record<string, number>>({});

    const restore = async (load: FolderLoad) => {
        const exportedStatus = await GetExportedStatus(load.dir);
        if (load.isStale()) return;
        setExported(new Set(Object.keys(exportedStatus || {})));

        // Restore persisted selections from previous session
        try {
            const savedSelections = await GetSelections(load.dir);
            if (load.isStale()) return;
            setPicked(new Set(Object.keys(savedSelections || {})));
        } catch (e) {
            if (load.isStale()) return;
            console.warn('[marks] failed to load selections:', e);
            setPicked(new Set());
        }

        try {
            const savedRatings = await GetRatingsForDirectory(load.dir);
            if (load.isStale()) return;
            setRatings(savedRatings || {});
        } catch (e) {
            if (load.isStale()) return;
            console.warn('[marks] failed to load ratings:', e);
            setRatings({});
        }
    };

    const togglePick = async (path: string) => {
        const newPicked = new Set(picked);
        const isPicked = !newPicked.has(path);
        if (isPicked) newPicked.add(path);
        else newPicked.delete(path);
        setPicked(newPicked);
        try {
            await ToggleSelection(path, dir, isPicked);
        } catch (e) {
            console.error('[marks] failed to save selection:', e);
            // Revert on error
            const reverted = new Set(newPicked);
            if (isPicked) reverted.delete(path);
            else reverted.add(path);
            setPicked(reverted);
        }
    };

    const setRating = useCallback(async (path: string, stars: number) => {
        setRatings(prev => ({ ...prev, [path]: stars }));
        try {
            await SetPhotoRating(path, stars);
        } catch (e) {
            console.error('[marks] failed to save rating:', e);
        }
    }, []);

    const rate = (path: string, stars: number) => setRating(path, (ratings[path] || 0) === stars ? 0 : stars);

    const markExported = (paths: string[]) => {
        setExported(prev => new Set([...prev, ...paths]));
        setPicked(prev => {
            const next = new Set(prev);
            paths.forEach(p => next.delete(p));
            return next;
        });
    };

    return { picked, exported, ratings, restore, togglePick, setRating, rate, markExported };
}
