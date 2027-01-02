// The one way an analysis starts. With the engine on this computer it starts at
// once. With a provider the run sheet opens, because photos are only sent by a run
// that the person confirmed. ESLint keeps RunAIAnalysis out of all other files.
import {useSyncExternalStore} from 'react';
import {ClearAIData, ContinueCloudRun, GetAppConfig, RunAIAnalysis} from '../../wailsjs/go/app/App';

export type Scope = 'missing' | 'picked' | 'shown' | 'all';

export interface AnalysisRequest {
    /** 'all' analyzes the folder again. */
    scope: Scope;
    forgetPeople: boolean;
}

/** askedBy is the assistant whose request opened the sheet. */
export type RunSheetRequest = AnalysisRequest & {dir: string; askedBy?: string};

let sheet: RunSheetRequest | null = null;
const listeners = new Set<() => void>();

function show(next: RunSheetRequest | null) {
    sheet = next;
    listeners.forEach(listener => listener());
}

const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
};

/** The run that the sheet asks about, or null while it is closed. */
export const useRunSheetRequest = () => useSyncExternalStore(subscribe, () => sheet);
export const closeRunSheet = () => show(null);

/** Whether a provider is chosen to describe photos. */
export async function cloudChosen(): Promise<boolean> {
    const chosen = (await GetAppConfig())?.aiProvider;
    return !!chosen && chosen !== 'local';
}

/** Analyzes on this computer only. It never sends anything. */
export const runLocally = (dir: string) => RunAIAnalysis(dir);

/** Goes on with a paused paid run, under the amount that was confirmed for it. */
export const continuePaidRun = (dir: string) => ContinueCloudRun(dir);

interface LocalStart {
    /** It is clear that the run starts now, without a question. */
    onStart?: () => void;
    /** The earlier results of an analysis from scratch are gone. */
    onCleared?: () => void;
}

export async function requestAnalysis(dir: string, request: AnalysisRequest, {onStart, onCleared}: LocalStart = {}): Promise<void> {
    if (await cloudChosen()) {
        show({dir, ...request});
        return;
    }
    onStart?.();
    if (request.scope === 'all') {
        await ClearAIData(dir, request.forgetPeople);
        // Only now, because everything is still there if clearing failed.
        onCleared?.();
    }
    await runLocally(dir);
}

/** Opens the run sheet for a caller's request. It never starts a run by itself. */
export async function reviewPaidAnalysis(dir: string, scope: Scope, askedBy?: string): Promise<void> {
    if (await cloudChosen()) show({dir, scope, forgetPeople: false, askedBy});
}
