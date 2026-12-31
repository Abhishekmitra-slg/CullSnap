import { useEffect, useState } from 'react';
import { GetPhotoDetails } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { reportError } from '../errorLog';
import { REST_MS } from '../loupe/usePictures';
import { useBackendEvent } from '../hooks/useBackendEvent';

export interface PhotoDetailsState {
    /** Null until the answer for this very photo is here. */
    details: app.PhotoDetails | null;
    failed: boolean;
}

/**
 * The details of the photo the inspector shows. path is '' while nothing is to be
 * loaded. revision changes when what is known about the photo has changed, so that
 * it is asked for again.
 */
export function usePhotoDetails(path: string, revision: string): PhotoDetailsState {
    const [answer, setAnswer] = useState<{ path: string; details: app.PhotoDetails | null } | null>(null);
    // Counts the writes of rating files, which change what is said about the stars.
    const [written, setWritten] = useState(0);
    useBackendEvent('ratings-changed', () => setWritten(n => n + 1));

    useEffect(() => {
        if (!path) return;
        let cancelled = false;
        const load = async () => {
            try {
                const details = await GetPhotoDetails(path);
                if (!cancelled) setAnswer({ path, details });
            } catch (e) {
                reportError('photo details', e);
                if (!cancelled) setAnswer({ path, details: null });
            }
        };
        // Not for the photos that a held arrow key passes.
        const rest = setTimeout(() => void load(), REST_MS);
        return () => {
            cancelled = true;
            clearTimeout(rest);
        };
    }, [path, revision, written]);

    const current = path && answer?.path === path ? answer : null;
    return { details: current?.details ?? null, failed: current !== null && current.details === null };
}
