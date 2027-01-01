import { useState, useEffect, useRef, useCallback } from 'react';
import { X, CheckCircle, AlertCircle, Loader, Download } from 'lucide-react';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import styles from './AIOnboardingModal.module.css';

interface Props {
    visible: boolean;
    onClose: () => void;
}

interface VLMStatus {
    state: string;
    modelName: string;
    backend: string;
    uptime: number;
    available: boolean;
    hardwareTier: string;
}

interface DownloadProgress {
    stage: 'model' | 'runtime';
    downloaded?: number;
    total?: number;
    model?: string;
    runtime?: string;
}

interface ModelOption {
    id: string;
    label: string;
    downloadSize: string;
    description: string;
    minTier: string;
}

const MODEL_OPTIONS: ModelOption[] = [
    {
        id: 'gemma-4-e4b-it',
        label: 'Gemma 4 E4B',
        downloadSize: '5.6 GB',
        description: 'Best quality',
        minTier: 'capable',
    },
    {
        id: 'gemma-4-e2b-it',
        label: 'Gemma 4 E2B',
        downloadSize: '3.8 GB',
        description: 'Faster, lighter',
        minTier: 'basic',
    },
];

const TIER_RANK: Record<string, number> = {
    power: 3,
    capable: 2,
    basic: 1,
    unsupported: 0,
};

function recommendedModel(tier: string): string {
    const rank = TIER_RANK[tier] ?? 0;
    if (rank >= TIER_RANK['capable']) {
        return 'gemma-4-e4b-it';
    }
    return 'gemma-4-e2b-it';
}

function tierMeetsMin(tier: string, minTier: string): boolean {
    return (TIER_RANK[tier] ?? 0) >= (TIER_RANK[minTier] ?? 0);
}

function formatBytes(bytes: number): string {
    if (bytes <= 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function AIOnboardingModal({ visible, onClose }: Props) {
    const [status, setStatus] = useState<VLMStatus | null>(null);
    const [statusLoading, setStatusLoading] = useState(false);
    const [statusError, setStatusError] = useState<string | null>(null);
    const [selectedModel, setSelectedModel] = useState<string>('');
    const [downloading, setDownloading] = useState(false);
    const [downloadError, setDownloadError] = useState<string | null>(null);
    const [complete, setComplete] = useState(false);
    const [progress, setProgress] = useState<DownloadProgress | null>(null);
    const unsubRef = useRef<(() => void) | null>(null);

    // Fetch hardware status on open
    useEffect(() => {
        if (!visible) return;

        // Reset modal state whenever it opens
        setStatus(null);
        setStatusError(null);
        setDownloading(false);
        setDownloadError(null);
        setComplete(false);
        setProgress(null);

        setStatusLoading(true);
        console.log('[vlm-onboarding] fetching VLM status');
        import('../../wailsjs/go/app/App').then((mod) => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const GetVLMStatus = (mod as any).GetVLMStatus as () => Promise<VLMStatus>;
            return GetVLMStatus();
        }).then((s: VLMStatus) => {
            console.log('[vlm-onboarding] status:', s);
            setStatus(s);
            if (s.available) {
                setSelectedModel(recommendedModel(s.hardwareTier));
            }
        }).catch((err: unknown) => {
            const msg = err instanceof Error ? err.message : String(err);
            console.error('[vlm-onboarding] status error:', msg);
            setStatusError(msg);
        }).finally(() => {
            setStatusLoading(false);
        });
    }, [visible]);

    // Subscribe to download progress events
    useEffect(() => {
        if (!visible || !downloading) return;

        const unsub = EventsOn('vlm:download-progress', (data: DownloadProgress) => {
            console.log('[vlm-onboarding] download progress:', data);
            setProgress(data);
        });
        unsubRef.current = unsub;

        return () => {
            unsub();
            unsubRef.current = null;
        };
    }, [visible, downloading]);

    const handleDownload = useCallback(() => {
        if (!selectedModel) return;
        setDownloading(true);
        setDownloadError(null);
        setProgress(null);
        console.log('[vlm-onboarding] starting download:', selectedModel);

        import('../../wailsjs/go/app/App').then((mod) => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const DownloadVLMModel = (mod as any).DownloadVLMModel as (modelName: string) => Promise<void>;
            return DownloadVLMModel(selectedModel);
        }).then(() => {
            console.log('[vlm-onboarding] download complete');
            setComplete(true);
            setDownloading(false);
            if (unsubRef.current) {
                unsubRef.current();
                unsubRef.current = null;
            }
        }).catch((err: unknown) => {
            const msg = err instanceof Error ? err.message : String(err);
            console.error('[vlm-onboarding] download error:', msg);
            setDownloadError(msg);
            setDownloading(false);
        });
    }, [selectedModel]);

    if (!visible) return null;

    const done = progress?.total ? Math.min(100, ((progress.downloaded ?? 0) / progress.total) * 100) : 0;

    return (
        <div role="dialog" aria-modal="true" aria-label="Set up AI analysis" className={styles.cover}>
            <div className={styles.box}>
                <div className={styles.header}>
                    <h2 className={styles.title}>Set up AI Description</h2>
                    <button className={styles.close} onClick={onClose} disabled={downloading} title="Close">
                        <X size={16} />
                    </button>
                </div>

                {statusLoading && (
                    <div className={styles.checking}>
                        <Loader size={16} className={styles.spinner} />
                        Checking hardware compatibility...
                    </div>
                )}

                {!statusLoading && statusError && (
                    <div className={styles.failed}>
                        <AlertCircle size={14} className={styles.sign} />
                        {statusError}
                    </div>
                )}

                {!statusLoading && status && !status.available && (
                    <div className={styles.unsupported}>This computer can’t run a description model.</div>
                )}

                {!statusLoading && status && status.available && !complete && (
                    <>
                        <div className={styles.section}>
                            <div className={styles.label}>Select model</div>
                            <div className={styles.models}>
                                {MODEL_OPTIONS.map(model => {
                                    const isSelected = selectedModel === model.id;
                                    const isRecommended = recommendedModel(status.hardwareTier) === model.id;
                                    const isCompatible = tierMeetsMin(status.hardwareTier, model.minTier);

                                    return (
                                        <button
                                            key={model.id}
                                            onClick={() => { if (isCompatible && !downloading) setSelectedModel(model.id); }}
                                            disabled={!isCompatible || downloading}
                                            className={[styles.model, isSelected && styles.selected, !isCompatible && styles.unfit].filter(Boolean).join(' ')}
                                        >
                                            <div className={styles.choice}>
                                                <div className={styles.radio}>
                                                    {isSelected && <div className={styles.dot} />}
                                                </div>
                                                <div>
                                                    <div className={styles.name}>
                                                        {model.label}
                                                        {isRecommended && <span className={styles.badge}>RECOMMENDED</span>}
                                                    </div>
                                                    <div className={styles.about}>{model.description}</div>
                                                </div>
                                            </div>
                                            <div className={styles.size}>{model.downloadSize}</div>
                                        </button>
                                    );
                                })}
                            </div>
                        </div>

                        {downloading && progress && (
                            <div className={styles.progress}>
                                <div className={styles.stage}>
                                    {progress.stage === 'model'
                                        ? `Downloading model${progress.model ? ` (${progress.model})` : ''}`
                                        : `Downloading runtime${progress.runtime ? ` (${progress.runtime})` : ''}`}
                                </div>
                                {progress.total != null && progress.total > 0 ? (
                                    <>
                                        <div className={styles.track}>
                                            <div className={styles.fill} style={{ width: `${done.toFixed(1)}%` }} />
                                        </div>
                                        <div className={styles.amounts}>
                                            <span>{formatBytes(progress.downloaded ?? 0)}</span>
                                            <span>{Math.round(done)}%</span>
                                            <span>{formatBytes(progress.total)}</span>
                                        </div>
                                    </>
                                ) : (
                                    <div className={styles.waiting}>
                                        <Loader size={13} className={styles.spinner} />
                                        Downloading...
                                    </div>
                                )}
                            </div>
                        )}

                        {downloading && !progress && (
                            <div className={`${styles.waiting} ${styles.starting}`}>
                                <Loader size={13} className={styles.spinner} />
                                Starting download...
                            </div>
                        )}

                        {downloadError && (
                            <div className={`${styles.failed} ${styles.downloadFailed}`}>
                                <AlertCircle size={13} className={styles.sign} />
                                {downloadError}
                            </div>
                        )}

                        <div className={styles.actions}>
                            <button className={`btn ${styles.button}`} onClick={onClose} disabled={downloading}>
                                Cancel
                            </button>
                            <button
                                className={`btn btn-primary ${styles.button} ${styles.confirm}`}
                                onClick={handleDownload}
                                disabled={!selectedModel || downloading}
                            >
                                {downloading ? (
                                    <>
                                        <Loader size={13} className={styles.spinner} />
                                        Downloading...
                                    </>
                                ) : (
                                    <>
                                        <Download size={13} />
                                        Download
                                    </>
                                )}
                            </button>
                        </div>
                    </>
                )}

                {complete && (
                    <div>
                        <div className={styles.complete}>
                            <CheckCircle size={18} className={styles.sign} />
                            <div>
                                <div className={styles.completeTitle}>Setup complete!</div>
                                <div className={styles.about}>
                                    The model is ready. AI descriptions will be available on next analysis.
                                </div>
                            </div>
                        </div>
                        <div className={styles.actions}>
                            <button className={`btn btn-primary ${styles.button} ${styles.done}`} onClick={onClose}>
                                Done
                            </button>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
}
