import { useCallback, useEffect, useRef, useState } from 'react';
import {
    AnnouncedRatingFiles, CheckRatingFiles, GetRatingFiles, ResolveRatings, SaveOlderRatings,
    ShownRatingQuestion,
} from '../../wailsjs/go/app/App';
import type {RatingFiles as BackendRatingFiles} from '../backend';
import { useBackendEvent } from './useBackendEvent';

/** What the user has to know or decide about the .xmp files of a folder. */
export interface RatingQuestion {
    /**
     * That files are written at all (told once), stars that differ, stars that could
     * not be saved, or earlier ratings without a file.
     */
    kind: 'announce' | 'differ' | 'failed' | 'earlier';
    count: number;
    /** Tells this question apart from one about other photos. */
    key: string;
    /** Which reading of the folder it comes from. */
    reading: number;
}

export interface RatingFiles {
    question: RatingQuestion | null;
    /** An answer is being carried out. */
    busy: boolean;
    useFileStars: () => void;
    keepOwnStars: () => void;
    saveEarlier: () => void;
    dismiss: () => void;
    /** Brings back the questions that were put aside. */
    askAgain: () => void;
    /** To be called when the question about differing stars is on screen. */
    onScreen: () => void;
}

interface State {
    dir: string;
    announce: boolean;
    questions: RatingQuestion[];
}

// One question at a time: what is new first, then what needs an answer.
function questions(dir: string, files: BackendRatingFiles, reading: number): RatingQuestion[] {
    const about = (kind: RatingQuestion['kind'], state: string, count: number): RatingQuestion => {
        const photos = Object.keys(files.photos ?? {}).filter(path => files.photos[path] === state).sort();
        return { kind, count, reading, key: [dir, kind, count, ...photos].join('\n') };
    };
    const all = [
        about('differ', 'conflict', files.toDecide),
        about('failed', 'failed', files.failed),
        about('earlier', 'unsaved', files.unsaved),
    ];
    return all.filter(q => q.count > 0);
}

/**
 * Follows how the stars of the open folder and its .xmp files stand. reload reads
 * the ratings again, because the backend may have taken some from the files.
 */
export function useRatingFiles(dir: string, reload: (dir: string) => Promise<void>): RatingFiles {
    const [state, setState] = useState<State | null>(null);
    const [announced, setAnnounced] = useState(false);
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
                setState({ dir: folder, announce: files.announce, questions: questions(folder, files, seq) });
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

    const current = state?.dir === dir ? state : null;
    const announcement: RatingQuestion | null = current?.announce && !announced
        ? { kind: 'announce', count: 0, key: 'announce', reading: 0 }
        : null;
    const question = announcement ?? current?.questions.find(q => !dismissed.has(q.key)) ?? null;

    const dismiss = () => {
        if (!question) return;
        if (question.kind === 'announce') {
            setAnnounced(true);
            AnnouncedRatingFiles().catch(e => console.error('[ratings] failed to save that the notice was seen:', e));
            return;
        }
        setDismissed(prev => new Set(prev).add(question.key));
    };

    const onScreen = useCallback(() => {
        ShownRatingQuestion(dir).catch(e => console.error('[ratings] failed to note that the question is shown:', e));
    }, [dir]);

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
        dismiss,
        onScreen,
        /** Brings back the questions that were put aside. */
        askAgain: () => setDismissed(new Set()),
    };
}
