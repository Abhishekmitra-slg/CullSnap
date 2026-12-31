import type { model } from '../wailsjs/go/models';

/** The parts of a shoot that the sidebar lists. */
export type ShootEntry = 'all' | 'picked' | 'unreviewed' | 'rejected' | 'similar';

/** What has been decided about the photos, by path. */
export interface Marks {
    picked: Set<string>;
    rejected: Set<string>;
    ratings: Record<string, number>;
    exported: Set<string>;
}

/** Reports whether a photo of the folder belongs to an entry. Similar shots were moved aside and are not among them. */
export function inEntry(photo: model.Photo, entry: ShootEntry, marks: Marks): boolean {
    switch (entry) {
    case 'all': return true;
    case 'picked': return marks.picked.has(photo.Path);
    case 'rejected': return marks.rejected.has(photo.Path);
    case 'unreviewed': return !marks.picked.has(photo.Path) && !marks.rejected.has(photo.Path)
        && !marks.ratings[photo.Path] && !marks.exported.has(photo.Path);
    case 'similar': return false;
    }
}
