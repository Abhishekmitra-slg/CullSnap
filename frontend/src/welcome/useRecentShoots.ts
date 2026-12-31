import { useCallback, useEffect, useState } from 'react';
import { FolderExists, GetRecentShoots, RemoveRecentFolder } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { newChoice } from '../hooks/latestChoice';
import { useBackendEvent } from '../hooks/useBackendEvent';

/** How long a drive may take to say whether a folder is there. */
export const CHECK_LIMIT_MS = 2_000;

/** What is wrong with a folder, if anything. 'slow' means its drive has not answered. */
export type FolderState = 'missing' | 'slow';

// A drive that sleeps or hangs must not hold up anything, so the answer is only
// waited for so long. Any other failure is left to the scan to report.
async function lookFor(dir: string): Promise<FolderState | null> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const limit = new Promise<FolderState>(resolve => {
        timer = setTimeout(() => resolve('slow'), CHECK_LIMIT_MS);
    });
    const look = FolderExists(dir)
        .then(exists => exists === false ? 'missing' as const : null)
        .catch((e: unknown) => {
            console.error('[welcome] failed to look for a folder:', e);
            return null;
        });
    const state = await Promise.race([look, limit]);
    clearTimeout(timer);
    return state;
}

/** The folders opened before, each checked in the background. */
export function useRecentShoots(open: (dir: string) => void) {
    const [shoots, setShoots] = useState<app.RecentShoot[]>([]);
    const [states, setStates] = useState<Record<string, FolderState | undefined>>({});

    const setState = (dir: string, state: FolderState | null) =>
        setStates(before => ({ ...before, [dir]: state ?? undefined }));

    const load = useCallback(() => {
        GetRecentShoots()
            .then(list => {
                setShoots(list || []);
                for (const { path } of list || []) void lookFor(path).then(state => setState(path, state));
            })
            .catch(e => console.error('[welcome] failed to list recent folders:', e));
    }, []);
    useEffect(load, [load]);
    // Imports of earlier versions get a new place during startup or "Move now".
    useBackendEvent('app-ready', load);
    useBackendEvent('imports-moved', load);

    // Once the welcome view is gone, another folder is open.
    useEffect(() => () => { newChoice(); }, []);

    // A folder that is clearly gone is not opened, since its drive may come back.
    const choose = async (dir: string) => {
        const stillWanted = newChoice();
        const state = await lookFor(dir);
        setState(dir, state);
        if (state !== 'missing' && stillWanted()) open(dir);
    };
    const remove = async (dir: string) => {
        try {
            await RemoveRecentFolder(dir);
            load();
        } catch (e) {
            console.error('[welcome] failed to remove a folder from the list:', e);
        }
    };

    return { shoots, states, choose, remove };
}
