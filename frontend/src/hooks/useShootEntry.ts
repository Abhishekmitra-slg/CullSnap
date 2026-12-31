import { useState } from 'react';
import type { model } from '../../wailsjs/go/models';
import type { FlagFilter } from '../filters/filtering';
import { inEntry, type Marks, type ShootEntry } from '../shootEntries';

/**
 * Which part of the open shoot the sidebar marks, and which photos the filters
 * then start from. Picked and Unreviewed are the same state as their chips, so
 * that the two can't disagree. Only Similar shots is the sidebar's own.
 */
export function useShootEntry(
    photosDir: string, photos: model.Photo[], moved: model.Photo[], marks: Marks,
    flag: FlagFilter, setFlag: (flag: FlagFilter) => void,
) {
    const [chosen, setChosen] = useState({ dir: '', similar: false });
    // Another folder starts with all of its photos. A chip leaves Similar shots for good.
    if (chosen.similar && flag !== 'any') setChosen({ dir: photosDir, similar: false });
    const similar = chosen.similar && chosen.dir === photosDir && flag === 'any';
    const entry: ShootEntry = flag === 'picked' || flag === 'unreviewed' ? flag : similar ? 'similar' : 'all';

    return {
        entry,
        photos: similar ? moved : photos,
        count: (of: ShootEntry) => of === 'all' ? photos.length
            : of === 'similar' ? moved.length : photos.filter(p => inEntry(p, of, marks)).length,
        select: (next: ShootEntry) => {
            setChosen({ dir: photosDir, similar: next === 'similar' });
            setFlag(next === 'picked' || next === 'unreviewed' ? next : 'any');
        },
    };
}
