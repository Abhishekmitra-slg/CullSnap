import { useEffect, useState } from 'react';
import { GetMarkMakers } from '../../wailsjs/go/app/App';
import type { MarkMaker } from '../backend';
import { reportError } from '../errorLog';
import type { Marks } from './useMarks';

// A held key makes many marks, which are read once it stops.
const SETTLE_MS = 500;

const NOBODY: Record<string, MarkMaker> = {};

/** Who gave the marks of the photos in dir, by path. Read again when marks change. */
export function useMarkMakers(dir: string, marks: Pick<Marks, 'picked' | 'rejected' | 'ratings' | 'allSaved'>): Record<string, MarkMaker> {
    const { picked, rejected, ratings, allSaved } = marks;
    const [read, setRead] = useState<{ dir: string; makers: Record<string, MarkMaker> }>({ dir: '', makers: NOBODY });
    useEffect(() => {
        if (!dir) return;
        let late = false;
        const timer = setTimeout(() => {
            // The screen shows a mark before it is saved, and a save can take long.
            allSaved()
                .then(() => late ? null : GetMarkMakers(dir))
                .then(list => { if (!late && list) setRead({ dir, makers: Object.fromEntries(list.map(m => [m.path, m])) }); })
                .catch(err => reportError('reading who marked the photos', err));
        }, SETTLE_MS);
        return () => { late = true; clearTimeout(timer); };
    }, [dir, picked, rejected, ratings, allSaved]);
    // Never what was read of another folder.
    return read.dir === dir ? read.makers : NOBODY;
}
