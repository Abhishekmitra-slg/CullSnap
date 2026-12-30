import { useCallback, useEffect, useState } from 'react';
import { ClearAIData, GetAIScoringStatus, RunAIAnalysis } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { useBackendEvent } from './useBackendEvent';

/** State of the photo description engine. */
export interface VLMStatus {
    state: string;
    modelName: string;
    backend: string;
}

/** Whether photos can be analyzed, and the current run. */
export interface AIRun {
    enabled: boolean;
    providerName: string;
    providerReady: boolean;
    vlmStatus: VLMStatus | null;
    isAnalyzing: boolean;
    /** Why the last run could not start. */
    startError: string | null;
    /** Changes with every run, to remount what shows its progress. */
    runId: number;
    progressVisible: boolean;
    closeProgress: () => void;
    refreshStatus: () => void;
    start: () => void;
    /** Drops the results of the folder and analyzes it again. */
    startFromScratch: (forgetPeople: boolean) => void;
}

/**
 * Starts analyses of the folder. onStart is called when one begins and onCleared
 * once earlier results are gone.
 */
export function useAIRun(dir: string, onStart: () => void, onCleared: () => void): AIRun {
    const [enabled, setEnabled] = useState(false);
    const [providerName, setProviderName] = useState('');
    const [providerReady, setProviderReady] = useState(false);
    const [vlmStatus, setVlmStatus] = useState<VLMStatus | null>(null);
    const [isAnalyzing, setIsAnalyzing] = useState(false);
    const [startError, setStartError] = useState<string | null>(null);
    // A new id per run, so a finished run never hides the next one.
    const [runId, setRunId] = useState(0);
    const [progressVisible, setProgressVisible] = useState(false);

    const refreshStatus = useCallback(() => {
        GetAIScoringStatus().then((status: app.AIScoringStatus) => {
            console.log('[ai] status refreshed:', status);
            setEnabled(status?.enabled ?? false);
            if (status?.plugins && status.plugins.length > 0) {
                const ready = status.plugins.find(p => p.available);
                if (ready) {
                    setProviderReady(true);
                    setProviderName(ready.name || '');
                } else {
                    setProviderReady(false);
                    setProviderName(status.plugins[0]?.name || '');
                }
            }
        }).catch((err: unknown) => console.warn('[ai] status unavailable:', err));
    }, []);

    // The backend may still be starting, so load again once it reports ready.
    useBackendEvent('app-ready', refreshStatus);
    useEffect(() => { refreshStatus(); }, [refreshStatus]);

    useBackendEvent('ai:complete', (data: any) => {
        console.log('[ai] complete, clusters:', data?.clusters);
        setIsAnalyzing(false);
    });
    useBackendEvent('ai:error', (data: any) => {
        console.error('[ai] error:', data?.error || data?.message);
        setIsAnalyzing(false);
    });
    useBackendEvent('vlm:state-change', (evt: any) => {
        console.log('[vlm] state-change:', evt?.state, evt?.modelName);
        setVlmStatus({ state: evt.state, modelName: evt.modelName || '', backend: evt.backend || '' });
    });

    // The backend rejects before emitting any event when analysis cannot start,
    // so the progress dialog has to be told or it would wait forever.
    const failStart = (err: unknown) => {
        console.error('[ai] analysis failed to start:', err);
        setStartError(err instanceof Error ? err.message : String(err));
        setIsAnalyzing(false);
    };

    const begin = () => {
        setStartError(null);
        setRunId(id => id + 1);
        setIsAnalyzing(true);
        setProgressVisible(true);
        onStart();
    };

    const start = () => {
        if (!dir) return;
        begin();
        RunAIAnalysis(dir).catch(failStart);
    };

    const startFromScratch = (forgetPeople: boolean) => {
        if (!dir) return;
        console.debug('[ai] analyzing from scratch', { forgetPeople });
        begin();
        ClearAIData(dir, forgetPeople).then(() => {
            // Only now, because everything is still there if clearing failed.
            onCleared();
            return RunAIAnalysis(dir);
        }).catch(failStart);
    };

    return {
        enabled, providerName, providerReady, vlmStatus, isAnalyzing, startError, runId,
        progressVisible, closeProgress: () => setProgressVisible(false), refreshStatus, start, startFromScratch,
    };
}
