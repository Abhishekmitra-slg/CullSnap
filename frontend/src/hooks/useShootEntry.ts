import { useMemo, useState } from 'react';
import type { model } from '../../wailsjs/go/models';
import { inEntry, type Marks, type ShootEntry } from '../shootEntries';

/**
 * Which part of the open shoot the grid shows. The current photo stays until the
 * person moves on, even once it no longer fits: otherwise a pick in Unreviewed
 * would make the photo vanish under the pointer.
 */
export function useShootEntry(photosDir: string, photos: model.Photo[], moved: model.Photo[], marks: Marks, activePath: string) {
    const [chosen, setChosen] = useState<{ dir: string; entry: ShootEntry }>({ dir: '', entry: 'all' });
    // Another folder starts with all of its photos.
    const entry = chosen.dir === photosDir ? chosen.entry : 'all';

    // Whether the current photo belonged when it became current. Set during the
    // render, so that the photo is never missing for one frame.
    const [held, setHeld] = useState({ entry, path: '', belonged: false });
    if (held.entry !== entry || held.path !== activePath) {
        const active = photos.find(p => p.Path === activePath);
        setHeld({ entry, path: activePath, belonged: active !== undefined && inEntry(active, entry, marks) });
    }

    const list = (of: ShootEntry, keep?: string) =>
        of === 'similar' ? moved : photos.filter(p => p.Path === keep || inEntry(p, of, marks));
    const keep = held.belonged && held.entry === entry ? held.path : undefined;
    const { picked, ratings, exported } = marks;
    // The same list until something it is made of changes, so that the filters
    // and the order run only then.
    const shown = useMemo(
        () => entry === 'similar' ? moved
            : photos.filter(p => p.Path === keep || inEntry(p, entry, { picked, ratings, exported })),
        [entry, photos, moved, keep, picked, ratings, exported]);

    return {
        entry,
        photos: shown,
        count: (of: ShootEntry) => of === 'all' ? photos.length : list(of).length,
        /** Returns what the entry shows. */
        select: (next: ShootEntry) => {
            setChosen({ dir: photosDir, entry: next });
            return list(next);
        },
    };
}
