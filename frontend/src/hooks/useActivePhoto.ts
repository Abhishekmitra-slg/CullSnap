import { useCallback, useState } from 'react';
import { model } from '../../wailsjs/go/models';

/** Which way an arrow key moves the highlight. */
export type Direction = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown';

/** The highlighted photo, which the viewer shows. */
export interface ActivePhoto {
    /** The photo in the viewer. */
    photo: model.Photo | null;
    /** The path of the highlighted photo, '' for none. */
    path: string;
    /** Highlights a photo and shows it at once. */
    show: (photo: model.Photo | null) => void;
    /** Follows the photos of a folder load; `again` says that the folder was already shown. */
    follow: (photos: model.Photo[], again: boolean) => void;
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

/** Holds the highlighted photo. */
export function useActivePhoto(): ActivePhoto {
    const [photo, setPhoto] = useState<model.Photo | null>(null);
    const [path, setPath] = useState('');
    const show = useCallback((next: model.Photo | null) => {
        setPath(next?.Path ?? '');
        setPhoto(next);
    }, []);

    // A new folder starts at its first photo. A folder that is read again keeps
    // the current one; if its file is gone, whoever shows the list moves on.
    const follow = useCallback((photos: model.Photo[], again: boolean) => {
        const first = photos[0] ?? null;
        if (!again) {
            show(first);
            return;
        }
        setPhoto(current => current ? photos.find(p => p.Path === current.Path) ?? current : first);
        setPath(current => current || (first?.Path ?? ''));
    }, [show]);

    const step = (photos: model.Photo[], direction: Direction, columns: number) => {
        if (photos.length === 0) return null;
        const index = path ? photos.findIndex(p => p.Path === path) : -1;
        const to = target(index, photos.length, direction, columns);
        if (to === index || to < 0) return null;
        const next = photos[to];
        show(next);
        return next;
    };

    const update = useCallback((change: (current: model.Photo) => model.Photo) => {
        setPhoto(prev => prev ? change(prev) : prev);
    }, []);

    return { photo, path, show, follow, step, update };
}
