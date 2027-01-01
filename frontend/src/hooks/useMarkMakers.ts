import { useEffect, useState } from 'react';
import { GetMarkMakers } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';

// Marks are saved after the screen shows them, and a held key makes many.
const SETTLE_MS = 500;

const NOBODY: Record<string, string[]> = {};

/** Who gave the marks of the photos in dir, by path. Read again when marks change. */
export function useMarkMakers(dir: string, marks: { picked: unknown; rejected: unknown; ratings: unknown }): Record<string, string[]> {
    const { picked, rejected, ratings } = marks;
    const [read, setRead] = useState<{ dir: string; makers: Record<string, string[]> }>({ dir: '', makers: NOBODY });
    useEffect(() => {
        if (!dir) return;
        let late = false;
        const timer = setTimeout(() => {
            GetMarkMakers(dir)
                .then(makers => { if (!late) setRead({ dir, makers: makers ?? NOBODY }); })
                .catch(err => reportError('reading who marked the photos', err));
        }, SETTLE_MS);
        return () => { late = true; clearTimeout(timer); };
    }, [dir, picked, rejected, ratings]);
    // Never what was read of another folder.
    return read.dir === dir ? read.makers : NOBODY;
}
