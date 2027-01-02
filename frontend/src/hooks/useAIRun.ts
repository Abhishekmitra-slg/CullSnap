import { useCallback, useEffect, useRef, useState } from 'react';
import { GetAIScoringStatus } from '../../wailsjs/go/app/App';
import type {AIScoringStatus} from '../backend';
import { requestAnalysis, type Scope } from '../cloudai/runRequest';
import { useRunningAnalysisDir } from '../jobsStore';
import { useBackendEvent } from './useBackendEvent';

/** State of the photo description engine. */
export interface VLMStatus {
    state: string;
    modelName: string;
    backend: string;
}

/** What the last analysis found, in numbers. */
export interface AnalysisSummary {
    scored: number;
    faces: number;
    clusters: number;
    topScore: number;
    cancelled: boolean;
    /** Photos that got a description in this run. */
    described: number;
    compared: number;
    /** Photos without a description that the next analysis tries. */
    undescribed: number;
    /** Photos that the description model failed on too often to try again. */
    undescribable: number;
}

/** The latest photo that the description model wrote about. */
export interface Description {
    photoPath: string;
    explanation: string;
}

/** Whether photos can be analyzed, and the current run. */
export interface AIRun {
    enabled: boolean;
    providerName: string;
    providerReady: boolean;
    vlmStatus: VLMStatus | null;
    isAnalyzing: boolean;
    /** The folder of the running analysis, or ''. */
    analyzingDir: string;
    /** Why an analysis could not start. */
    problem: string | null;
    dismissProblem: () => void;
    summary: AnalysisSummary | null;
    description: Description | null;
    refreshStatus: () => void;
    start: () => void;
    /** Drops the results of the folder and analyzes it again. */
    startFromScratch: (forgetPeople: boolean) => void;
}

/**
 * Starts analyses of the folder. onCleared is called once earlier results are
 * gone. How far a run is comes with the list of jobs.
 */
export function useAIRun(dir: string, onCleared: () => void): AIRun {
    const [enabled, setEnabled] = useState(false);
    const [providerName, setProviderName] = useState('');
    const [providerReady, setProviderReady] = useState(false);
    const [vlmStatus, setVlmStatus] = useState<VLMStatus | null>(null);
    // Set here before the backend lists the run. The list also knows of one that was
    // continued from Activity, or that began before the page was loaded.
    const [startedDir, setAnalyzingDir] = useState('');
    const listedDir = useRunningAnalysisDir();
    const analyzingDir = startedDir || listedDir;
    const [problem, setProblem] = useState<string | null>(null);
    const [summary, setSummary] = useState<AnalysisSummary | null>(null);
    const [description, setDescription] = useState<Description | null>(null);
    const isAnalyzing = analyzingDir !== '';

    const refreshStatus = useCallback(() => {
        GetAIScoringStatus().then((status: AIScoringStatus) => {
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

    useBackendEvent('ai:complete', (data: Partial<AnalysisSummary> | undefined) => {
        console.log('[ai] complete:', data);
        setSummary({
            scored: 0, faces: 0, clusters: 0, topScore: 0, cancelled: false,
            described: 0, compared: 0, undescribed: 0, undescribable: 0, ...data,
        });
        setDescription(null);
        setAnalyzingDir('');
        refreshStatus();
    });
    useBackendEvent('ai:error', (data: any) => {
        console.error('[ai] error:', data?.error || data?.message);
        setDescription(null);
        setAnalyzingDir('');
    });
    useBackendEvent('ai:photo-described', (data: any) => {
        setDescription({ photoPath: data?.photoPath ?? '', explanation: data?.explanation ?? '' });
    });
    useBackendEvent('vlm:state-change', (evt: any) => {
        console.log('[vlm] state-change:', evt?.state, evt?.modelName);
        setVlmStatus({ state: evt.state, modelName: evt.modelName || '', backend: evt.backend || '' });
    });

    // The backend rejects before the run is listed as a job when it cannot start.
    const failStart = (err: unknown) => {
        console.error('[ai] analysis failed to start:', err);
        setProblem(`The analysis could not start: ${err instanceof Error ? err.message : String(err)}`);
        setAnalyzingDir('');
    };

    // Looking up who describes photos takes a moment, and a second click must not
    // start a second run in it.
    const asking = useRef(false);
    const request = (scope: Scope, forgetPeople: boolean) => {
        if (!dir || asking.current) return;
        // A second run would stop the first one, so it is refused.
        if (isAnalyzing) {
            if (dir !== analyzingDir) setProblem('One analysis runs at a time. Wait for it to end, or stop it in Activity.');
            return;
        }
        asking.current = true;
        setProblem(null);
        requestAnalysis(dir, { scope, forgetPeople }, {
            onStart: () => {
                setSummary(null);
                setAnalyzingDir(dir);
            },
            onCleared,
        }).catch(failStart).finally(() => { asking.current = false; });
    };

    const start = () => request('missing', false);

    const startFromScratch = (forgetPeople: boolean) => {
        console.debug('[ai] analyzing from scratch', { forgetPeople });
        request('all', forgetPeople);
    };

    return {
        enabled, providerName, providerReady, vlmStatus, isAnalyzing, analyzingDir,
        problem, dismissProblem: () => setProblem(null), summary, description, refreshStatus, start, startFromScratch,
    };
}
