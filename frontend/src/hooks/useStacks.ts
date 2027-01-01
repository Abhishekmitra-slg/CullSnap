import { useMemo, useState } from 'react';
import type { model } from '../../wailsjs/go/models';
import { stackPhotos, type SimilarShots } from '../stacks';

const CLOSED: ReadonlySet<string> = new Set();

/**
 * Which stacks of similar shots are open, and the photos to show with them. The
 * caller opens the stack that hides the current photo.
 */
export function useStacks(
    dir: string, shown: model.Photo[], present: model.Photo[], groups: SimilarShots[],
) {
    const [opened, setOpened] = useState({ dir: '', ids: CLOSED });
    const open = opened.dir === dir ? opened.ids : CLOSED;
    const stacked = useMemo(() => stackPhotos(shown, present, groups, open), [shown, present, groups, open]);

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
