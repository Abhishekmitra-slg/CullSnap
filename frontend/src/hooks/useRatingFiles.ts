import { useCallback, useEffect, useRef, useState } from 'react';
import {
    CheckRatingFiles, GetRatingFiles, ResolveRatings, SaveOlderRatings,
} from '../../wailsjs/go/app/App';
import { useBackendEvent } from './useBackendEvent';

/** What the user has to know or decide about the .xmp files of a folder. */
export interface RatingQuestion {
    /** Stars that differ, stars that could not be saved, or earlier ratings without a file. */
    kind: 'differ' | 'failed' | 'earlier';
    count: number;
}

export interface RatingFiles {
    question: RatingQuestion | null;
    /** An answer is being carried out. */
    busy: boolean;
    useFileStars: () => void;
    keepOwnStars: () => void;
    saveEarlier: () => void;
    dismiss: () => void;
}

interface Counts {
    dir: string;
    toDecide: number;
    failed: number;
    unsaved: number;
}

// One question at a time, the one that needs an answer first.
function questions(counts: Counts): RatingQuestion[] {
    const all: RatingQuestion[] = [
        { kind: 'differ', count: counts.toDecide },
        { kind: 'failed', count: counts.failed },
        { kind: 'earlier', count: counts.unsaved },
    ];
    return all.filter(q => q.count > 0);
}

/**
 * Follows how the stars of the open folder and its .xmp files stand. reload reads
 * the ratings again, because the backend may have taken some from the files.
 */
export function useRatingFiles(dir: string, reload: (dir: string) => Promise<void>): RatingFiles {
    const [counts, setCounts] = useState<Counts | null>(null);
    const [busy, setBusy] = useState(false);
    const [dismissed, setDismissed] = useState<ReadonlySet<string>>(new Set());
    const dirRef = useRef(dir);
    // Only the newest answer counts: an older one can arrive after it.
    const readRef = useRef(0);

    const read = useCallback(async (folder: string) => {
        const seq = ++readRef.current;
        try {
            const files = await GetRatingFiles(folder);
            if (files && seq === readRef.current && folder === dirRef.current) {
                setCounts({ dir: folder, toDecide: files.toDecide, failed: files.failed, unsaved: files.unsaved });
            }
        } catch (e) {
            console.error('[ratings] failed to read the state of the .xmp files:', e);
        }
    }, []);

    useEffect(() => {
        dirRef.current = dir;
        if (dir) void read(dir);
    }, [dir, read]);

    useBackendEvent<string>('ratings-changed', folder => {
        if (folder !== dir) return;
        void reload(dir);
        void read(dir);
    });

    // Another program may have changed a file while the window was away.
    useEffect(() => {
        if (!dir) return;
        const check = () => {
            CheckRatingFiles(dir).catch(e => console.error('[ratings] failed to check the .xmp files:', e));
        };
        window.addEventListener('focus', check);
        return () => window.removeEventListener('focus', check);
    }, [dir]);

    const key = (q: RatingQuestion) => `${dir}\n${q.kind}\n${q.count}`;
    const question = counts?.dir === dir ? questions(counts).find(q => !dismissed.has(key(q))) ?? null : null;

    const answer = async (carryOut: () => Promise<void>) => {
        setBusy(true);
        try {
            await carryOut();
        } catch (e) {
            console.error('[ratings] failed to answer:', e);
        }
        await read(dir);
        setBusy(false);
    };

    return {
        question,
        busy,
        useFileStars: () => void answer(() => ResolveRatings(dir, true)),
        keepOwnStars: () => void answer(() => ResolveRatings(dir, false)),
        saveEarlier: () => void answer(() => SaveOlderRatings(dir)),
        dismiss: () => { if (question) setDismissed(prev => new Set(prev).add(key(question))); },
    };
}
