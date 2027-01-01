import { useMemo, useState } from 'react';
import type { model } from '../../wailsjs/go/models';
import { stackPhotos, type SimilarShots } from '../stacks';

const CLOSED: ReadonlySet<string> = new Set();

/**
 * Which stacks of similar shots are open, and the photos to show with them. The
 * stack of the current photo opens by itself if it would hide it, as after an
 * undo or a click on a face. Not for the first photo, which nobody has gone to:
 * when the groups arrive with a folder, its stack stays closed and the caller
 * moves on to the photo on screen.
 */
export function useStacks(
    dir: string, shown: model.Photo[], present: model.Photo[], groups: SimilarShots[], current: string,
) {
    const [opened, setOpened] = useState({ dir: '', ids: CLOSED });
    const open = opened.dir === dir ? opened.ids : CLOSED;
    const stacked = useMemo(() => stackPhotos(shown, present, groups, open), [shown, present, groups, open]);
    const hides = stacked.hidden.get(current);
    // Set during the render, so that the photo is never missing for one frame.
    if (hides !== undefined && current !== shown[0]?.Path) setOpened({ dir, ids: new Set(open).add(hides) });

    return {
        ...stacked,
        setOpen: (id: string, isOpen: boolean) => {
            const ids = new Set(open);
            if (isOpen) ids.add(id);
            else ids.delete(id);
            setOpened({ dir, ids });
        },
        /** For "Select all", which must leave no photo out unseen. */
        openAll: () => {
            const ids = new Set(open);
            for (const id of stacked.hidden.values()) ids.add(id);
            setOpened({ dir, ids });
        },
    };
}
