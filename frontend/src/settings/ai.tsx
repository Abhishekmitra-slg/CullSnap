import { useCallback, useEffect, useRef, useState } from 'react';
import {
    ClearAllVLMData, DeleteVLMModel, DownloadAIModels, GetAIScoringStatus, GetAIStorageInfo, GetAIWeights, GetTokenUsageSummary,
    GetVLMCustomInstructions, GetVLMDetailedStatus, SetAIWeights, SetVLMCustomInstructions, StartVLMEngine, StopVLMEngine,
} from '../../wailsjs/go/app/App';
import { app, storage } from '../../wailsjs/go/models';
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
        const missing = (status?.plugins ?? []).filter(plugin => !plugin.available);
        if (status?.hasModels && missing.length === 0) return 'installed' as const;
        const onlyEyes = status?.ready && missing.every(plugin => plugin.category === 'expression');
        return onlyEyes ? 'eyes-missing' as const : 'missing' as const;
    })
    .catch(e => {
        console.warn('[settings] failed to load the model status:', e);
        return 'missing' as const;
    });

export function ModelDownload() {
    const [state, setState] = useState<'idle' | 'busy' | 'ready'>('idle');
    const [problem, setProblem] = useState<string | null>(null);
    useEffect(() => {
        void modelState().then(found => { if (found === 'installed') setState('ready'); });
    }, []);
    const download = async () => {
        setState('busy');
        setProblem(null);
        try {
            await DownloadAIModels();
            // A download can succeed and a model still fail to load.
            const found = await modelState();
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
                {state === 'ready' && <span role="status" className={styles.muted}>Models ready</span>}
            </div>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
        </div>
    );
}

/** The engine that describes photos. */
export function Engine({ setupOpen, onSetUp }: { setupOpen: boolean; onSetUp: () => void }) {
    const [status, setStatus] = useState<app.VLMDetailedStatus | null>(null);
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
            {status && <div>State: {status.state}</div>}
            {status?.setupIssue && <div role="alert" className={styles.warning}>{status.setupIssue}</div>}
            {status?.modelName && (
                <>
                    <div>{status.modelName} — {status.backend} — {status.hardwareTier} tier</div>
                    <div className={styles.muted}>
                        Inferences: {status.inferCount ?? 0}{status.ramUsageMB ? ` · Memory: ${status.ramUsageMB} MB` : ''} · Restarts: {status.restartCount ?? 0}
                        {ready && status.uptime ? ` · Up: ${status.uptime}` : ''}
                    </div>
                </>
            )}
            {modelCheck !== null && <div role="status">Checking the model: {modelCheck}%</div>}
            <div className={styles.buttons}>
                {status?.modelName ? (
                    <>
                        <Button size="small" busy={busy} disabled={ready} onClick={() => void run('The engine could not start', StartVLMEngine)}>Start</Button>
                        <Button size="small" busy={busy} disabled={!ready} onClick={() => void run('The engine could not stop', StopVLMEngine)}>Stop</Button>
                        <Button size="small" kind="quiet" onClick={onSetUp}>Change model</Button>
                    </>
                ) : (
                    <Button size="small" onClick={onSetUp}>Set up AI model</Button>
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
        await report('aiWeights', () => SetAIWeights(app.AIWeightsConfig.createFrom(next)));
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

export function Instructions({ report, labels }: { report: Report; labels: { 'aria-labelledby': string; 'aria-describedby': string | undefined } }) {
    const [text, setText] = useState('');
    const saved = useRef('');
    const latest = useRef('');
    const change = (next: string) => {
        latest.current = next;
        setText(next);
    };

    useEffect(() => {
        GetVLMCustomInstructions().then(found => {
            saved.current = found ?? '';
            change(found ?? '');
        }).catch(e => console.error('[settings] failed to load the custom instructions:', e));
    }, []);

    const save = () => {
        const value = latest.current;
        if (value === saved.current) return;
        void report('aiInstructions', async () => {
            // The answer is the text without what was refused.
            const kept = await SetVLMCustomInstructions(value);
            saved.current = kept;
            change(kept);
        });
    };
    // Closing the view while the box has the focus sends no blur.
    const saveNow = useRef(save);
    useEffect(() => { saveNow.current = save; });
    useEffect(() => () => saveNow.current(), []);

    return (
        <div className={styles.block}>
            <textarea {...labels} className={styles.instructions} maxLength={500} value={text}
                placeholder="e.g. Prefer photos with natural lighting. Penalise motion blur."
                onChange={e => change(e.target.value)} onBlur={save} />
            <div className={styles.muted}>{text.length}/500</div>
        </div>
    );
}

export function TokenUse() {
    const [rows, setRows] = useState<storage.TokenUsageSummary[] | null>(null);
    useEffect(() => {
        GetTokenUsageSummary().then(found => setRows(found ?? []))
            .catch(e => console.error('[settings] failed to load the token use:', e));
    }, []);
    if (!rows) return null;
    if (rows.length === 0) return <div className={styles.muted}>No descriptions yet</div>;
    return (
        <div className={styles.block}>
            {rows.map(row => (
                <div key={row.provider}>
                    {row.provider}: {row.totalPhotos} photos
                    {/* An engine that reports no counts must not read as one that used none. */}
                    {(row.totalInput > 0 || row.totalOutput > 0) && `, ${row.totalInput.toLocaleString()} tokens in, ${row.totalOutput.toLocaleString()} out`}
                </div>
            ))}
        </div>
    );
}

const MB = 1024 * 1024;

/** Disk space of the AI files; asks again when `version` changes. */
export function AIStorage({ version }: { version: number }) {
    const [info, setInfo] = useState<app.AIStorageInfo | null>(null);
    useEffect(() => {
        GetAIStorageInfo().then(setInfo).catch(e => console.error('[settings] failed to load the AI storage:', e));
    }, [version]);
    if (!info) return null;
    return (
        <div className={styles.block}>
            <div>{formatBytes((info.totalMB ?? 0) * MB)} in total</div>
            <div className={styles.muted}>
                Model {info.modelSizeMB ?? 0} MB · Engine {info.runtimeSizeMB ?? 0} MB · Scores {info.scoresDBSizeMB ?? 0} MB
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
                    title={asked === 'model' ? 'Delete the model and the engine?' : 'Clear the AI data?'}
                    description={asked === 'model'
                        ? 'The downloaded model and engine files are deleted. They can be downloaded again. Your photos are not touched.'
                        : `All descriptions, rankings and token counts are deleted and can’t be brought back. ${paidNote(paid)}Your photos are not touched.`}
                    confirmLabel={asked === 'model' ? 'Delete' : 'Clear'}
                    onConfirm={() => void remove(asked)}
                    onClose={() => setAsked(null)}
                />
            )}
        </div>
    );
}
