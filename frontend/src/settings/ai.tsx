import { useCallback, useEffect, useRef, useState } from 'react';
import {
    ClearAIRecord, ClearAllVLMData, DeleteVLMModel, DownloadAIModels, ExportAIRecord, GetAIScoringStatus, GetAIStorageInfo, GetAIWeights,
    GetVLMDetailedStatus, SetAIWeights, StartVLMEngine, StopVLMEngine,
} from '../../wailsjs/go/app/App';
import {AIWeightsConfig, type AIStorageInfo, type VLMDetailedStatus} from '../backend';
import { modelStateText } from '../aiWords';
import { useModelCheck } from '../hooks/useModelCheck';
import { AlertDialog } from '../ui/AlertDialog/AlertDialog';
import { Button } from '../ui/Button/Button';
import { formatBytes, Slider } from './fields';
import { messageOf } from './useSettings';
import styles from './settings.module.css';

type Report = (id: string, change: () => Promise<unknown>) => Promise<boolean>;

// Every model has to load: one damaged model is enough to need the download again,
// although the others can still score photos.
const modelState = () => GetAIScoringStatus()
    .then(status => {
        const missingBytes = status?.missingBytes ?? 0;
        const missing = (status?.plugins ?? []).filter(plugin => !plugin.available);
        if (status?.hasModels && missing.length === 0) return { found: 'installed' as const, missingBytes };
        const onlyEyes = status?.ready && missing.every(plugin => plugin.category === 'expression');
        return { found: onlyEyes ? 'eyes-missing' as const : 'missing' as const, missingBytes };
    })
    .catch(e => {
        console.warn('[settings] failed to load the model status:', e);
        return { found: 'missing' as const, missingBytes: 0 };
    });

export function ModelDownload() {
    const [state, setState] = useState<'idle' | 'busy' | 'ready'>('idle');
    const [problem, setProblem] = useState<string | null>(null);
    const [missingBytes, setMissingBytes] = useState(0);
    useEffect(() => {
        void modelState().then(status => {
            setMissingBytes(status.missingBytes);
            if (status.found === 'installed') setState('ready');
        });
    }, []);
    const download = async () => {
        setState('busy');
        setProblem(null);
        try {
            await DownloadAIModels();
            // A download can succeed and a model still fail to load.
            const { found, missingBytes: left } = await modelState();
            setMissingBytes(left);
            setState(found === 'installed' ? 'ready' : 'idle');
            if (found === 'eyes-missing') {
                setProblem('Scoring is ready, but the eye check could not be installed. The log says why.');
            } else if (found === 'missing') {
                setProblem('A model was downloaded but could not be loaded. The log says why.');
            }
        } catch (e) {
            console.warn('[settings] model download failed:', e);
            setProblem(`The download failed: ${messageOf(e)}`);
            setState('idle');
        }
    };
    return (
        <div className={styles.block}>
            <div className={styles.buttons}>
                {state !== 'ready' && <Button size="small" busy={state === 'busy'} onClick={() => void download()}>Download models</Button>}
                {state !== 'ready' && missingBytes > 0 && <span className={styles.muted}>{formatBytes(missingBytes)} to download</span>}
                {state === 'ready' && <span role="status" className={styles.muted}>Models ready</span>}
            </div>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
        </div>
    );
}

/** CullSnap's model that describes photos. */
export function Engine({ setupOpen, onSetUp }: { setupOpen: boolean; onSetUp: () => void }) {
    const [status, setStatus] = useState<VLMDetailedStatus | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    const modelCheck = useModelCheck();

    const load = useCallback(() => GetVLMDetailedStatus().then(setStatus)
        .catch(e => console.error('[settings] failed to load the engine status:', e)), []);
    // Runs again when the model setup window closes, so its result shows here.
    useEffect(() => { if (!setupOpen) void load(); }, [setupOpen, load]);

    const run = async (what: string, change: () => Promise<unknown>) => {
        setBusy(true);
        setProblem(null);
        try {
            await change();
        } catch (e) {
            console.error('[settings] engine:', e);
            setProblem(`${what}: ${messageOf(e)}`);
        }
        await load();
        setBusy(false);
    };

    const ready = status?.state === 'ready';
    return (
        <div className={styles.block}>
            {status && <div>{modelStateText(status.state, !!status.modelName)}</div>}
            {status?.setupIssue && <div role="alert" className={styles.warning}>{status.setupIssue}</div>}
            {status?.modelName && (
                <>
                    <div>{status.modelName} — {status.backend} — {status.hardwareTier} tier</div>
                    <div className={styles.muted}>
                        Requests: {status.inferCount ?? 0}{status.ramUsageMB ? ` · Memory: ${status.ramUsageMB} MB` : ''} · Restarts: {status.restartCount ?? 0}
                        {ready && status.uptime ? ` · Up: ${status.uptime}` : ''}
                    </div>
                </>
            )}
            {modelCheck !== null && <div role="status">Checking the model: {modelCheck}%</div>}
            <div className={styles.buttons}>
                {status?.modelName ? (
                    <>
                        <Button size="small" busy={busy} disabled={ready} onClick={() => void run('The description model could not start', StartVLMEngine)}>Start</Button>
                        <Button size="small" busy={busy} disabled={!ready} onClick={() => void run('The description model could not stop', StopVLMEngine)}>Stop</Button>
                        <Button size="small" kind="quiet" onClick={onSetUp}>Change model</Button>
                    </>
                ) : (
                    <Button size="small" onClick={onSetUp}>Download a description model</Button>
                )}
            </div>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
        </div>
    );
}

const DEFAULT_WEIGHTS = { aesthetic: 0.3, sharpness: 0.2, face: 0.2, composition: 0.3 };
type Weights = typeof DEFAULT_WEIGHTS;
const WEIGHTS: { key: keyof Weights; label: string }[] = [
    { key: 'aesthetic', label: 'Aesthetic (AI)' },
    { key: 'sharpness', label: 'Sharpness' },
    { key: 'face', label: 'Face quality' },
    { key: 'composition', label: 'Composition (AI)' },
];

// The part of the whole that one weight is, beside the sum of the others.
const share = (weight: number, others: number) =>
    weight + others > 0 ? `${Math.round((weight / (weight + others)) * 100)}%` : '0%';

export function Weights({ report }: { report: Report }) {
    const [weights, setWeights] = useState<Weights | null>(null);

    // An answer that was asked for before the newest change would undo it on screen.
    const asked = useRef(0);
    const load = useCallback(() => {
        const mine = ++asked.current;
        return GetAIWeights().then(found => {
            if (mine !== asked.current) return;
            setWeights({
                aesthetic: found?.aesthetic ?? DEFAULT_WEIGHTS.aesthetic,
                sharpness: found?.sharpness ?? DEFAULT_WEIGHTS.sharpness,
                face: found?.face ?? DEFAULT_WEIGHTS.face,
                composition: found?.composition ?? DEFAULT_WEIGHTS.composition,
            });
        }).catch(e => console.error('[settings] failed to load the score weights:', e));
    }, []);
    useEffect(() => { void load(); }, [load]);

    if (!weights) return null;
    const save = async (next: Weights) => {
        asked.current++;
        setWeights(next);
        await report('aiWeights', () => SetAIWeights(AIWeightsConfig.createFrom(next)));
        await load();
    };
    const total = WEIGHTS.reduce((sum, { key }) => sum + weights[key], 0);
    return (
        <div className={styles.block}>
            {WEIGHTS.map(({ key, label }) => (
                <div key={key} className={styles.item}>
                    <span>{label}</span>
                    <Slider labels={{ 'aria-label': label }} min={0} max={100} step={5} value={Math.round(weights[key] * 100)}
                        // Of the total with this value in it, also while the slider is dragged.
                        format={value => share(value / 100, total - weights[key])}
                        onCommit={value => void save({ ...weights, [key]: value / 100 })} />
                </div>
            ))}
            <div className={styles.buttons}>
                <Button size="small" kind="quiet" onClick={() => void save(DEFAULT_WEIGHTS)}>Reset weights</Button>
            </div>
        </div>
    );
}

const MB = 1024 * 1024;

/** Disk space of the AI files; asks again when `version` changes. */
export function AIStorage({ version }: { version: number }) {
    const [info, setInfo] = useState<AIStorageInfo | null>(null);
    useEffect(() => {
        GetAIStorageInfo().then(setInfo).catch(e => console.error('[settings] failed to load the AI storage:', e));
    }, [version]);
    if (!info) return null;
    return (
        <div className={styles.block}>
            <div>{formatBytes((info.totalMB ?? 0) * MB)} in total</div>
            <div className={styles.muted}>
                Model {info.modelSizeMB ?? 0} MB · Program to run it {info.runtimeSizeMB ?? 0} MB · Scores {info.scoresDBSizeMB ?? 0} MB
            </div>
        </div>
    );
}

/** What clearing costs when descriptions came from a provider. */
function paidNote(paid: number): string {
    if (paid === 0) return '';
    const came = paid === 1 ? '1 description came' : `${paid.toLocaleString()} descriptions came`;
    return `${came} from an AI provider, and making ${paid === 1 ? 'it' : 'them'} again costs money. What you spent stays counted. `;
}

export function AIRecordExport() {
    const [busy, setBusy] = useState(false);
    const [outcome, setOutcome] = useState<{failed: boolean; text: string} | null>(null);
    const [asked, setAsked] = useState(false);

    const clear = async () => {
        setAsked(false);
        setBusy(true);
        setOutcome(null);
        try {
            await ClearAIRecord();
            setOutcome({failed: false, text: 'The record is cleared'});
        } catch (e) {
            console.error('[settings] failed to clear the record of AI use:', e);
            setOutcome({failed: true, text: `The record could not be cleared: ${messageOf(e)}`});
        }
        setBusy(false);
    };

    const save = async () => {
        setBusy(true);
        setOutcome(null);
        try {
            const path = await ExportAIRecord();
            if (path) setOutcome({failed: false, text: `Saved to ${path}`});
        } catch (e) {
            console.error('[settings] failed to export the record of AI use:', e);
            setOutcome({failed: true, text: `The record could not be saved: ${messageOf(e)}`});
        }
        setBusy(false);
    };

    return (
        <div className={styles.block}>
            <div className={styles.buttons}>
                <Button size="small" busy={busy} onClick={() => void save()}>Save the record of AI use…</Button>
                <Button size="small" kind="quiet" busy={busy} onClick={() => setAsked(true)}>Clear the record…</Button>
            </div>
            {outcome && (
                <div role={outcome.failed ? 'alert' : 'status'} className={outcome.failed ? styles.failed : styles.muted}>
                    {outcome.text}
                </div>
            )}
            {asked && (
                <AlertDialog
                    danger
                    title="Clear the record of AI use?"
                    description="The list of what was done to which photo, and by what, is deleted and can’t be brought back. Your photos, marks, scores and descriptions stay. Runs that count towards use stay under Earlier AI work, without their folder or photos, and suggestions still waiting for your answer stay too."
                    confirmLabel="Clear"
                    onConfirm={() => void clear()}
                    onClose={() => setAsked(false)}
                />
            )}
        </div>
    );
}

export function AIData({ onDeleted }: { onDeleted: () => void }) {
    const [asked, setAsked] = useState<'scores' | 'model' | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    const [paid, setPaid] = useState(0);

    // Counted before the dialog opens, so that it never asks without saying.
    const askScores = async () => {
        setProblem(null);
        try {
            setPaid((await GetAIStorageInfo())?.paidDescriptions ?? 0);
            setAsked('scores');
        } catch (e) {
            console.error('[settings] failed to count the descriptions:', e);
            setProblem(`The AI data could not be counted: ${messageOf(e)}`);
        }
    };

    const remove = async (what: 'scores' | 'model') => {
        setAsked(null);
        setBusy(true);
        setProblem(null);
        try {
            await (what === 'model' ? DeleteVLMModel() : ClearAllVLMData());
        } catch (e) {
            console.error('[settings] failed to delete AI data:', e);
            setProblem(`${what === 'model' ? 'The model' : 'The AI data'} could not be deleted: ${messageOf(e)}`);
        }
        setBusy(false);
        onDeleted();
    };

    return (
        <div className={styles.block}>
            <div className={styles.buttons}>
                <Button size="small" busy={busy} onClick={() => void askScores()}>Clear AI data</Button>
                <Button size="small" busy={busy} onClick={() => setAsked('model')}>Delete model</Button>
            </div>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            {asked && (
                <AlertDialog
                    danger
                    title={asked === 'model' ? 'Delete the description model?' : 'Clear the AI data?'}
                    description={asked === 'model'
                        ? 'The downloaded files of the description model are deleted. They can be downloaded again. Your photos are not touched.'
                        : `All descriptions, rankings and the token counts of this computer are deleted and can’t be brought back. ${paidNote(paid)}Your photos are not touched.`}
                    confirmLabel={asked === 'model' ? 'Delete' : 'Clear'}
                    onConfirm={() => void remove(asked)}
                    onClose={() => setAsked(null)}
                />
            )}
        </div>
    );
}
