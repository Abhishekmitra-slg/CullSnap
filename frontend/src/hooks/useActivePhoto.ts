import { useCallback, useEffect, useRef, useState } from 'react';
import { model } from '../../wailsjs/go/models';

/** How long the viewer waits, so that holding an arrow key doesn't load every photo passed. */
const VIEWER_DELAY_MS = 80;

/** Which way an arrow key moves the highlight. */
export type Direction = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown';

/** The highlighted photo, and the one the viewer shows. */
export interface ActivePhoto {
    /** The photo in the viewer, which follows the highlight a little later. */
    photo: model.Photo | null;
    /** The path of the highlighted photo, '' for none. */
    path: string;
    /** Highlights a photo and shows it at once. */
    show: (photo: model.Photo | null) => void;
    /** Moves the highlight through the grid, stopping at both ends. Returns where it went. */
    step: (photos: model.Photo[], direction: Direction, columns: number) => model.Photo | null;
    update: (change: (photo: model.Photo) => model.Photo) => void;
}

// Returns where the highlight goes. An index of -1 means that no listed photo has it.
function target(index: number, count: number, direction: Direction, columns: number): number {
    switch (direction) {
    case 'ArrowRight': return Math.min(index + 1, count - 1);
    case 'ArrowLeft': return index > 0 ? index - 1 : index;
    case 'ArrowDown': return Math.min(index + columns, count - 1);
    case 'ArrowUp': return index - columns >= 0 ? index - columns : index;
    }
}

/** Holds the highlighted photo and the one the viewer shows. */
export function useActivePhoto(): ActivePhoto {
    const [photo, setPhoto] = useState<model.Photo | null>(null);
    const [path, setPath] = useState('');
    const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    useEffect(() => () => {
        if (timerRef.current) clearTimeout(timerRef.current);
    }, []);

    const show = useCallback((next: model.Photo | null) => {
        // A photo that the viewer was still waiting for must not replace this one.
        if (timerRef.current) clearTimeout(timerRef.current);
        setPath(next?.Path ?? '');
        setPhoto(next);
    }, []);

    const step = (photos: model.Photo[], direction: Direction, columns: number) => {
        if (photos.length === 0) return null;
        const index = path ? photos.findIndex(p => p.Path === path) : -1;
        const to = target(index, photos.length, direction, columns);
        if (to === index || to < 0) return null;
        const next = photos[to];
        setPath(next.Path);
        if (timerRef.current) clearTimeout(timerRef.current);
        timerRef.current = setTimeout(() => setPhoto(next), VIEWER_DELAY_MS);
        document.getElementById(`thumb-${next.Path.replace(/[^a-zA-Z0-9]/g, '-')}`)
            ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
        return next;
    };

    const update = useCallback((change: (current: model.Photo) => model.Photo) => {
        setPhoto(prev => prev ? change(prev) : prev);
    }, []);

    return { photo, path, show, step, update };
}
