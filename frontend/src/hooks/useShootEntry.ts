import type { model } from '../../wailsjs/go/models';
import type { FlagFilter } from '../filters/filtering';
import { inEntry, type Marks, type ShootEntry } from '../shootEntries';

/**
 * Which part of the open shoot the sidebar marks. Picked, Unreviewed and Rejected
 * are the same state as their chips, so that the two can't disagree.
 */
export function useShootEntry(
    photos: model.Photo[], marks: Marks, flag: FlagFilter, setFlag: (flag: FlagFilter) => void,
) {
    const entry: ShootEntry = flag === 'any' ? 'all' : flag;

    return {
        entry,
        count: (of: ShootEntry) => of === 'all' ? photos.length : photos.filter(p => inEntry(p, of, marks)).length,
        select: (next: ShootEntry) => setFlag(next === 'all' ? 'any' : next),
    };
}
