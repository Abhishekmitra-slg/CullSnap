import { useState, useEffect, useRef, useCallback } from 'react';
import { X, CheckCircle, Circle, Loader, AlertCircle } from 'lucide-react';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { CancelAIAnalysis } from '../../wailsjs/go/app/App';
import { useModelCheck } from '../hooks/useModelCheck';
import { baseName } from '../paths';

type StepStatus = 'pending' | 'running' | 'done' | 'error';

interface Step {
    key: string;
    label: string;
    status: StepStatus;
    count?: number;
    total?: number;
    detail?: string;
}

interface CompleteSummary {
    scored: number;
    faces: number;
    clusters: number;
    topScore: number;
    cancelled: boolean;
    /** Photos that got a description in this run. */
    described: number;
    /** Photos without a description that the next analysis tries. */
    undescribed: number;
    /** Photos that the description model failed on too often to try again. */
    undescribable: number;
}

const photosWith = (n: number, one: string, many: string) => (n === 1 ? `1 photo ${one}` : `${n} photos ${many}`);

interface Props {
    visible: boolean;
    /** Why the backend refused to start; no events follow in that case. */
    startError: string | null;
    onClose: () => void;
    onComplete: () => void;
}

const INITIAL_STEPS: Step[] = [
    { key: 'scan', label: 'Scanning photos', status: 'pending' },
    { key: 'filter', label: 'Filtering candidates', status: 'pending' },
    { key: 'score', label: 'Scoring photos', status: 'pending' },
    { key: 'cluster', label: 'Clustering faces', status: 'pending' },
    { key: 'describe', label: 'Describing photos (AI)', status: 'pending' as const },
    { key: 'rank', label: 'Ranking photos (AI)', status: 'pending' as const },
];

export function AIProgressModal({ visible, startError, onClose, onComplete }: Props) {
    const [steps, setSteps] = useState<Step[]>(INITIAL_STEPS);
    const [errorMsg, setErrorMsg] = useState<string | null>(null);
    const [warning, setWarning] = useState<string | null>(null);
    const [complete, setComplete] = useState(false);
    const [summary, setSummary] = useState<CompleteSummary | null>(null);
    const [elapsed, setElapsed] = useState(0);
    const [eta, setEta] = useState<string | null>(null);
    const [minimized, setMinimized] = useState(false);
    const modelCheck = useModelCheck();
    const [latestResult, setLatestResult] = useState<{ photoPath: string; explanation: string; aesthetic: number } | null>(null);
    const startTimeRef = useRef<number>(0);
    const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const scoreStartRef = useRef<{ time: number; count: number } | null>(null);

    // Reset state when modal opens
    useEffect(() => {
        if (!visible) return;
        setSteps(INITIAL_STEPS);
        setErrorMsg(null);
        setWarning(null);
        setComplete(false);
        setSummary(null);
        setElapsed(0);
        setEta(null);
        setMinimized(false);
        setLatestResult(null);
        startTimeRef.current = Date.now();
        scoreStartRef.current = null;

        if (timerRef.current) clearInterval(timerRef.current);
        timerRef.current = setInterval(() => {
            setElapsed(Math.floor((Date.now() - startTimeRef.current) / 1000));
        }, 1000);

        return () => {
            if (timerRef.current) {
                clearInterval(timerRef.current);
                timerRef.current = null;
            }
        };
    }, [visible]);

    // Declared after the reset effect so a refusal is never wiped by it.
    useEffect(() => {
        if (!visible || !startError) return;
        setErrorMsg(startError);
        setMinimized(false);
        if (timerRef.current) {
            clearInterval(timerRef.current);
            timerRef.current = null;
        }
    }, [visible, startError]);

    const updateStep = useCallback((key: string, patch: Partial<Step>) => {
        setSteps(prev => prev.map(s => s.key === key ? { ...s, ...patch } : s));
    }, []);

    useEffect(() => {
        if (!visible) return;

        const stepStarted = (data: any) => {
            console.log('[ai-modal] step-started:', data);
            const key = data?.step ?? '';
            // Map backend step names to our keys
            const mapped = mapStep(key);
            if (!mapped) return;
            setSteps(prev => prev.map(s =>
                s.key === mapped
                    ? { ...s, status: 'running', count: 0, total: data?.total ?? 0, detail: data?.detail }
                    : s
            ));
        };

        const stepProgress = (data: any) => {
            const key = mapStep(data?.step ?? '');
            if (!key) return;
            const count = data?.current ?? 0;
            const total = data?.total ?? 0;
            if (key === 'score') {
                if (!scoreStartRef.current) {
                    scoreStartRef.current = { time: Date.now(), count };
                } else if (count > scoreStartRef.current.count) {
                    const elapsed = (Date.now() - scoreStartRef.current.time) / 1000;
                    const rate = (count - scoreStartRef.current.count) / elapsed;
                    const remaining = total - count;
                    if (rate > 0 && remaining > 0) {
                        const secsLeft = remaining / rate;
                        if (secsLeft < 60) {
                            setEta(`~${Math.ceil(secsLeft)}s`);
                        } else {
                            const m = Math.floor(secsLeft / 60);
                            const s = Math.ceil(secsLeft % 60);
                            setEta(`~${m}m ${s}s`);
                        }
                    }
                }
            }
            updateStep(key, { count, total, status: 'running' });
        };

        const stepCompleted = (data: any) => {
            console.log('[ai-modal] step-completed:', data);
            const key = mapStep(data?.step ?? '');
            if (!key) return;
            updateStep(key, { status: 'done', count: data?.count, detail: data?.detail });
            if (key === 'score') setEta(null);
            if (key === 'describe') setLatestResult(null);
        };

        // One optional step failed; the run itself continues.
        const stepFailed = (data: any) => {
            const key = mapStep(data?.step ?? '');
            if (!key) return;
            updateStep(key, { status: 'error' });
            setWarning(data?.error ?? 'A step failed');
        };

        const errorHandler = (data: any) => {
            const msg = data?.error || data?.message || 'Unknown error';
            console.error('[ai-modal] error:', msg);
            setErrorMsg(msg);
            // The minimized pill cannot show errors.
            setMinimized(false);
            setSteps(prev => prev.map(s =>
                s.status === 'running' ? { ...s, status: 'error' } : s
            ));
            if (timerRef.current) {
                clearInterval(timerRef.current);
                timerRef.current = null;
            }
        };

        const completeHandler = (data: any) => {
            console.log('[ai-modal] complete:', data);
            if (timerRef.current) {
                clearInterval(timerRef.current);
                timerRef.current = null;
            }
            setEta(null);
            // After a cancel, the steps that did not finish must not look done.
            if (!data?.cancelled) {
                setSteps(prev => prev.map(s => s.status !== 'error' ? { ...s, status: 'done' } : s));
            }
            setSummary({
                scored: data?.scored ?? 0,
                faces: data?.faces ?? 0,
                clusters: data?.clusters ?? 0,
                topScore: data?.topScore ?? 0,
                cancelled: data?.cancelled ?? false,
                described: data?.described ?? 0,
                undescribed: data?.undescribed ?? 0,
                undescribable: data?.undescribable ?? 0,
            });
            setComplete(true);
        };

        const photoDescribed = (data: any) => {
            console.log('[ai-modal] photo-described:', data?.photoPath);
            setLatestResult({
                photoPath: data?.photoPath ?? '',
                explanation: data?.explanation ?? '',
                aesthetic: data?.aesthetic ?? 0,
            });
        };

        const unsub1 = EventsOn('ai:step-started', stepStarted);
        const unsub2 = EventsOn('ai:step-progress', stepProgress);
        const unsub3 = EventsOn('ai:step-completed', stepCompleted);
        const unsub4 = EventsOn('ai:error', errorHandler);
        const unsub5 = EventsOn('ai:complete', completeHandler);
        const unsub7 = EventsOn('ai:step-failed', stepFailed);
        const unsub6 = EventsOn('ai:photo-described', photoDescribed);

        return () => {
            unsub1();
            unsub2();
            unsub3();
            unsub4();
            unsub5();
            unsub6();
            unsub7();
        };
    }, [visible, updateStep]);

    const handleCancel = useCallback(() => {
        CancelAIAnalysis().catch((err: unknown) => console.warn('[ai-modal] cancel failed:', err));
    }, []);

    const handleViewResults = useCallback(() => {
        onComplete();
        onClose();
    }, [onComplete, onClose]);

    const formatElapsed = (s: number): string => {
        const m = Math.floor(s / 60);
        const sec = s % 60;
        return `${m}:${sec.toString().padStart(2, '0')}`;
    };

    if (!visible) return null;

    const endTitle = summary?.cancelled ? 'Analysis cancelled' : 'Analysis complete';
    const endColor = summary?.cancelled ? 'var(--color-star)' : 'var(--color-text-2)';

    if (minimized) {
        const activeStep = steps.find(s => s.status === 'running');
        const progressText = modelCheck !== null && !complete
            ? `Checking the AI model (${modelCheck}%)`
            : activeStep && !complete
            ? activeStep.label + (activeStep.total && activeStep.total > 0
                ? ` (${activeStep.count ?? 0}/${activeStep.total})`
                : '')
            : complete ? endTitle : 'Waiting...';

        return (
            <div
                onClick={() => !complete && setMinimized(false)}
                style={{
                    position: 'fixed', bottom: 16, right: 16,
                    zIndex: 'var(--layer-dialog)',
                    background: complete ? 'var(--color-surface)' : 'var(--color-raised)',
                    border: complete ? '1px solid var(--color-text-2)' : '1px solid var(--color-control-line)',
                    borderRadius: 24,
                    padding: '8px 16px',
                    display: 'flex', alignItems: 'center', gap: 10,
                    boxShadow: 'var(--shadow-float)',
                    cursor: complete ? 'default' : 'pointer',
                    minWidth: 200,
                    maxWidth: 320,
                }}
            >
                {complete ? (
                    <CheckCircle size={14} style={{ color: endColor, flexShrink: 0 }} />
                ) : (
                    <Loader size={14} style={{ color: 'var(--color-primary)', animation: 'spin 1s linear infinite', flexShrink: 0 }} />
                )}
                <span style={{ flex: 1, fontSize: 'var(--font-12)', color: complete ? endColor : 'var(--color-text-2)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {progressText}
                </span>
                {!complete && eta && (
                    <span style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)', flexShrink: 0 }}>{eta}</span>
                )}
                {complete ? (
                    <button
                        onClick={handleViewResults}
                        style={{
                            background: 'none', border: '1px solid var(--color-control-line)',
                            borderRadius: 10, padding: '2px 8px',
                            color: 'var(--color-text)', fontSize: 'var(--font-12)', cursor: 'pointer', flexShrink: 0,
                        }}
                    >
                        View
                    </button>
                ) : (
                    <button
                        onClick={e => { e.stopPropagation(); setMinimized(false); }}
                        style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--color-text-3)', padding: 0, flexShrink: 0, fontSize: 'var(--font-12)' }}
                        title="Expand"
                    >
                        <X size={12} />
                    </button>
                )}
            </div>
        );
    }

    return (
        <div role="dialog" aria-modal="true" aria-label="AI analysis" style={{
            position: 'fixed', top: 0, left: 0, right: 0, bottom: 0,
            zIndex: 'var(--layer-dialog)',
            background: 'var(--color-scrim)',
            backdropFilter: 'blur(4px)',
            display: 'flex', alignItems: 'center', justifyContent: 'center',
        }}>
            <div style={{
                background: 'var(--color-raised)',
                border: '1px solid var(--color-line)',
                borderRadius: 12,
                padding: 28,
                width: 420,
                maxWidth: '90vw',
                boxShadow: 'var(--shadow-float)',
            }}>
                {/* Header */}
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 20 }}>
                    <h2 style={{ margin: 0, fontSize: 'var(--font-15)', fontWeight: 600, color: 'var(--color-text)' }}>
                        AI Analysis
                    </h2>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                        {!complete && (
                            <button
                                onClick={() => setMinimized(true)}
                                style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--color-text-3)', padding: 4, fontSize: 'var(--font-15)', lineHeight: 1 }}
                                title="Minimize"
                            >
                                &minus;
                            </button>
                        )}
                        <button
                            onClick={onClose}
                            style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--color-text-3)', padding: 4 }}
                            title="Close"
                        >
                            <X size={16} />
                        </button>
                    </div>
                </div>

                {complete && summary ? (
                    /* Summary view */
                    <div>
                        {warning && (
                            <div style={{ display: 'flex', gap: 8, marginBottom: 12, fontSize: 'var(--font-12)', color: 'var(--color-star)' }}>
                                <AlertCircle size={14} style={{ flexShrink: 0, marginTop: 1 }} />
                                {warning}
                            </div>
                        )}
                        <div style={{
                            background: 'var(--color-surface)',
                            border: '1px solid var(--color-line)',
                            borderRadius: 8,
                            padding: '12px 16px',
                            marginBottom: 16,
                        }}>
                            <div style={{ color: endColor, fontWeight: 600, fontSize: 'var(--font-13)', marginBottom: 8 }}>
                                {endTitle}
                            </div>
                            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '6px 12px' }}>
                                <SummaryRow label="Photos analyzed" value={summary.scored} />
                                <SummaryRow label="Faces detected" value={summary.faces} />
                                <SummaryRow label="People clusters" value={summary.clusters} />
                                <SummaryRow label="Top score" value={Number(summary.topScore.toFixed(2))} />
                                {summary.described > 0 && <SummaryRow label="Photos described" value={summary.described} />}
                            </div>
                            {summary.undescribed > 0 && (
                                <p style={{ margin: '8px 0 0', fontSize: 'var(--font-12)', color: 'var(--color-text-2)' }}>
                                    {photosWith(summary.undescribed, 'has', 'have')} no description yet. Click "Analyze with AI" to continue.
                                </p>
                            )}
                            {summary.undescribable > 0 && (
                                <p style={{ margin: '8px 0 0', fontSize: 'var(--font-12)', color: 'var(--color-text-3)' }}>
                                    {photosWith(summary.undescribable, 'has', 'have')} no description because the AI failed on {summary.undescribable === 1 ? 'it' : 'them'} several times.
                                </p>
                            )}
                        </div>
                        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                            <button
                                className="btn"
                                style={{ fontSize: 'var(--font-13)', padding: '6px 14px' }}
                                onClick={onClose}
                            >
                                Close
                            </button>
                            <button
                                className="btn btn-primary"
                                style={{ fontSize: 'var(--font-13)', padding: '6px 14px' }}
                                onClick={handleViewResults}
                            >
                                View Results
                            </button>
                        </div>
                    </div>
                ) : (
                    /* Progress view */
                    <div>
                        {errorMsg && (
                            <div style={{
                                background: 'var(--color-surface)',
                                border: '1px solid var(--color-reject)',
                                borderRadius: 6,
                                padding: '8px 12px',
                                marginBottom: 16,
                                display: 'flex', alignItems: 'flex-start', gap: 8,
                                fontSize: 'var(--font-12)', color: 'var(--color-reject)',
                            }}>
                                <AlertCircle size={14} style={{ flexShrink: 0, marginTop: 1 }} />
                                {errorMsg}
                            </div>
                        )}

                        {/* Steps */}
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, marginBottom: 20 }}>
                            {steps.map(step => (
                                <div key={step.key}>
                                    <StepRow step={step} />
                                    {step.key === 'describe' && step.status === 'running' && latestResult && (
                                        <div style={{
                                            marginLeft: 24, marginTop: 6,
                                            background: 'var(--color-surface)',
                                            border: '1px solid var(--color-line)',
                                            borderRadius: 6,
                                            padding: '6px 10px',
                                        }}>
                                            <div style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)', marginBottom: 2, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                                {baseName(latestResult.photoPath)}
                                            </div>
                                            <div style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-2)', lineHeight: 1.4, display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
                                                {latestResult.explanation}
                                            </div>
                                            {latestResult.aesthetic > 0 && (
                                                <div style={{ fontSize: 'var(--font-11)', color: 'var(--color-primary)', marginTop: 3 }}>
                                                    aesthetic {latestResult.aesthetic.toFixed(2)}
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>
                            ))}
                        </div>

                        {modelCheck !== null && !errorMsg && (
                            <div role="status" style={{ marginBottom: 16, fontSize: 'var(--font-12)', color: 'var(--color-text-2)', lineHeight: 1.4 }}>
                                Checking the AI model files: {modelCheck}%
                                <div style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)' }}>
                                    This happens only when the files are new or have changed. On a slow disk it can take a few minutes.
                                </div>
                            </div>
                        )}

                        {/* Footer */}
                        <div style={{
                            display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                            borderTop: '1px solid var(--color-line)', paddingTop: 14,
                        }}>
                            <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-12)' }}>
                                {formatElapsed(elapsed)}{eta ? ` · ${eta} remaining` : ''}
                            </span>
                            {!errorMsg ? (
                                <button
                                    onClick={handleCancel}
                                    style={{
                                        background: 'none', border: '1px solid var(--color-control-line)',
                                        borderRadius: 6, padding: '4px 12px',
                                        color: 'var(--color-reject)', fontSize: 'var(--font-12)', cursor: 'pointer',
                                    }}
                                >
                                    Cancel
                                </button>
                            ) : (
                                <button
                                    onClick={onClose}
                                    style={{
                                        background: 'none', border: '1px solid var(--color-control-line)',
                                        borderRadius: 6, padding: '4px 12px',
                                        color: 'var(--color-text-2)', fontSize: 'var(--font-12)', cursor: 'pointer',
                                    }}
                                >
                                    Close
                                </button>
                            )}
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}

function StepRow({ step }: { step: Step }) {
    const pct = step.total && step.total > 0
        ? Math.min(100, Math.round((step.count ?? 0) / step.total * 100))
        : 0;

    return (
        <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                <StepIcon status={step.status} />
                <span style={{
                    flex: 1, fontSize: 'var(--font-13)',
                    color: step.status === 'done' ? 'var(--color-text-3)' : step.status === 'error' ? 'var(--color-reject)' : 'var(--color-text-2)',
                }}>
                    {step.label}
                </span>
                {step.status === 'running' && step.total != null && step.total > 0 && (
                    <span style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)' }}>
                        {step.count ?? 0} / {step.total}
                    </span>
                )}
                {step.status === 'done' && step.count != null && step.total == null && (
                    <span style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)' }}>{step.count}</span>
                )}
            </div>
            {step.status === 'running' && step.total != null && step.total > 0 && (
                <div style={{
                    marginLeft: 24, marginTop: 4,
                    background: 'var(--color-line)', borderRadius: 2, height: 3, overflow: 'hidden',
                }}>
                    <div style={{
                        height: '100%',
                        width: `${pct}%`,
                        background: 'var(--color-primary)',
                        transition: 'width 200ms ease-out',
                        borderRadius: 2,
                    }} />
                </div>
            )}
        </div>
    );
}

function StepIcon({ status }: { status: StepStatus }) {
    switch (status) {
        case 'done':
            return <CheckCircle size={16} style={{ color: 'var(--color-text-2)' }} />;
        case 'running':
            return (
                <Loader
                    size={16}
                    style={{ color: 'var(--color-primary)', animation: 'spin 1s linear infinite' }}
                />
            );
        case 'error':
            return <AlertCircle size={16} style={{ color: 'var(--color-reject)' }} />;
        default:
            return <Circle size={16} style={{ color: 'var(--color-control-line)' }} />;
    }
}

function SummaryRow({ label, value }: { label: string; value: number }) {
    return (
        <>
            <span style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-3)' }}>{label}</span>
            <span style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-2)', fontWeight: 600 }}>{value}</span>
        </>
    );
}

function mapStep(step: string): string | null {
    const m: Record<string, string> = {
        scan: 'scan',
        scanning: 'scan',
        filter: 'filter',
        filtering: 'filter',
        score: 'score',
        scoring: 'score',
        cluster: 'cluster',
        clustering: 'cluster',
        describe: 'describe',
        describing: 'describe',
        rank: 'rank',
        ranking: 'rank',
    };
    return m[step.toLowerCase()] ?? null;
}
