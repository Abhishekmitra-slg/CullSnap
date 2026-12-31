import { useState, useRef, useEffect, useCallback } from 'react';
import {
    X, ChevronDown, ChevronRight, Sparkles, Users, Eye, EyeOff, MoreHorizontal,
} from 'lucide-react';
import {
    GetPhotoAIScore,
    RenameFaceCluster,
    MergeFaceClusters,
    HideFaceCluster,
    CancelAIAnalysis,
} from '../../wailsjs/go/app/App';
import { baseName } from '../paths';
import { MergePeopleModal } from './MergePeopleModal';
import { PersonMenu } from './PersonMenu';
import { PersonPicture } from './PersonPicture';
import './AIPanel.css';

type TabId = 'scores' | 'rankings' | 'faces';

interface AIProgressData {
    scored: number;
    total: number;
    phase: string;
}

interface AIClusterData {
    id: number;
    label: string;
    count: number;
    thumbnail: string;
}

interface Props {
    visible: boolean;
    currentDir: string;
    onClose: () => void;
    activePhotoPath: string;
    analysisProgress: AIProgressData | null;
    isAnalyzing: boolean;
    clusters: AIClusterData[];
    hiddenPeople: AIClusterData[];
    aiScores: Record<string, { score: number; faceCount: number }>;
    faceFilter: number[];
    onFilterByFace: (clusterIds: number[]) => void;
    /** Called after renaming, merging or hiding a person. Also after a failure,
     *  because the list shown is then likely out of date. */
    onPeopleChanged: () => void;
    onSortByScore: (enabled: boolean) => void;
    onMinQuality: (threshold: number) => void;
    onHasFacesFilter: (enabled: boolean) => void;
    providerName: string;
    providerReady: boolean;
    onOpenSettings: () => void;
    onReanalyze?: () => void;
}

/** Reports whether the analysis chose the name, as opposed to the user. */
const isAutoNamed = (label: string) => /^Person \d+$/.test(label);

function scoreColor(score: number): string {
    if (score >= 80) return 'green';
    if (score >= 50) return 'yellow';
    return 'red';
}

function SubScoreBar({ label, value, color }: { label: string; value: number; color: string }) {
    const pct = Math.round(Math.min(1, Math.max(0, value)) * 100);
    return (
        <div className="ai-score-bar-container" style={{ marginBottom: 4 }}>
            <span className="ai-score-label" style={{ minWidth: 80 }}>{label}</span>
            <div style={{ display: 'flex', alignItems: 'center', gap: 4, flex: 1 }}>
                <div className="ai-score-bar" style={{ flex: 1 }}>
                    <div
                        className="ai-score-bar-fill"
                        style={{ width: `${pct}%`, background: color }}
                    />
                </div>
                <span className="ai-score-value" style={{ color, minWidth: 28, textAlign: 'right' }}>{pct}</span>
            </div>
        </div>
    );
}

export default function AIPanel({
    visible, currentDir, onClose, activePhotoPath, analysisProgress, isAnalyzing,
    clusters, hiddenPeople, aiScores, faceFilter, onFilterByFace, onPeopleChanged, onSortByScore, onMinQuality,
    onHasFacesFilter, providerName, providerReady, onOpenSettings, onReanalyze,
}: Props) {
    // Section collapse state
    const [statusOpen, setStatusOpen] = useState(true);
    const [filterOpen, setFilterOpen] = useState(false);

    // Tab state
    const [activeTab, setActiveTab] = useState<TabId>('scores');

    // Face chip state
    const [editingLabel, setEditingLabel] = useState<number | null>(null);
    const [editValue, setEditValue] = useState('');
    // The person whose menu started a merge, and then the one chosen to merge with.
    const [mergeSource, setMergeSource] = useState<number | null>(null);
    const [mergeWith, setMergeWith] = useState<number | null>(null);
    const facesRef = useRef<HTMLDivElement>(null);
    const [showHidden, setShowHidden] = useState(false);
    const [contextMenu, setContextMenu] = useState<{ x: number; y: number; clusterId: number } | null>(null);

    // Selected photo AI data
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const [photoScore, setPhotoScore] = useState<any>(null);

    // VLM score for active photo
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const [vlmScore, setVlmScore] = useState<any>(null);

    // Rankings section
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const [rankings, setRankings] = useState<any[]>([]);

    // Stale VLM indicator
    const [staleVLM, setStaleVLM] = useState(false);

    // Filter state
    const [sortByScore, setSortByScore] = useState(false);
    const [minQuality, setMinQuality] = useState(0);
    const [hasFaces, setHasFaces] = useState(false);

    // Elapsed time for analysis
    const [elapsed, setElapsed] = useState(0);
    const elapsedRef = useRef<ReturnType<typeof setInterval> | null>(null);

    // Track analysis start for elapsed timer
    useEffect(() => {
        if (isAnalyzing) {
            setElapsed(0);
            elapsedRef.current = setInterval(() => setElapsed(prev => prev + 1), 1000);
        } else if (elapsedRef.current) {
            clearInterval(elapsedRef.current);
            elapsedRef.current = null;
        }
        return () => { if (elapsedRef.current) clearInterval(elapsedRef.current); };
    }, [isAnalyzing]);

    // Auto-expand status section during analysis
    useEffect(() => {
        if (isAnalyzing) setStatusOpen(true);
    }, [isAnalyzing]);

    // Load photo AI score when active photo changes or an analysis ends
    // The overall score also changes when the photo is described or the weights are edited.
    const activeScore = activePhotoPath ? aiScores[activePhotoPath]?.score : undefined;
    useEffect(() => {
        if (!activePhotoPath) {
            setPhotoScore(null);
            return;
        }
        GetPhotoAIScore(activePhotoPath)
            .then((result: unknown) => setPhotoScore(result))
            .catch((err: unknown) => {
                console.warn('Failed to get photo AI score:', err);
                setPhotoScore(null);
            });
    }, [activePhotoPath, isAnalyzing, activeScore]);

    // Load VLM score when active photo changes or an analysis ends
    useEffect(() => {
        if (!activePhotoPath) {
            setVlmScore(null);
            return;
        }
        console.debug('[AIPanel] fetching VLM score for', activePhotoPath);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        import('../../wailsjs/go/app/App').then((mod: any) => {
            return mod.GetVLMScoresForPhoto(activePhotoPath) as Promise<unknown>;
        }).then((result: unknown) => {
            console.debug('[AIPanel] VLM score result:', result);
            setVlmScore(result);
        }).catch((err: unknown) => {
            console.warn('[AIPanel] Failed to get VLM score:', err);
            setVlmScore(null);
        });
    }, [activePhotoPath, isAnalyzing, activeScore]);

    // Rankings carry the names of the people, so they change along with them.
    const visiblePeople = clusters.map(c => `${c.id}:${c.label}`).join('\n');

    // Load rankings and stale VLM status when panel becomes visible and we have scored photos
    useEffect(() => {
        if (!visible) return;
        if (currentDir) {
            console.debug('[AIPanel] fetching VLM rankings for folder', currentDir);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            import('../../wailsjs/go/app/App').then((mod: any) => {
                return mod.GetVLMRankingsForFolder(currentDir) as Promise<unknown>;
            }).then((result: unknown) => {
                console.debug('[AIPanel] VLM rankings result:', result);
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                setRankings(Array.isArray(result) ? (result as any[]) : []);
            }).catch((err: unknown) => {
                console.warn('[AIPanel] Failed to get VLM rankings:', err);
                setRankings([]);
            });
        }

        console.debug('[AIPanel] checking stale VLM status');
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        import('../../wailsjs/go/app/App').then((mod: any) => {
            return mod.GetStaleVLMStatus() as Promise<unknown>;
        }).then((result: unknown) => {
            console.debug('[AIPanel] stale VLM status:', result);
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const status = result as any;
            setStaleVLM(typeof status?.stale === 'boolean' ? status.stale : false);
        }).catch((err: unknown) => {
            console.warn('[AIPanel] Failed to get stale VLM status:', err);
            setStaleVLM(false);
        });
    }, [visible, aiScores, visiblePeople, currentDir]);

    const closeContextMenu = useCallback(() => setContextMenu(null), []);

    // A new analysis can remove either person while the user is choosing.
    const mergePerson = clusters.find(c => c.id === mergeSource);
    const mergePartner = mergePerson && clusters.find(c => c.id === mergeWith);
    const merging = mergePerson !== undefined;

    // Merging can't be undone, so a name that the user typed is only dropped when they say so.
    const mergeChoices = (() => {
        if (!mergePerson || !mergePartner) return [];
        const named = [mergePerson, mergePartner].filter(p => !isAutoNamed(p.label));
        if (named.length === 0) return [mergePartner];
        return named.length === 2 && named[0].label === named[1].label ? [mergePartner] : named;
    })();

    const endMerge = useCallback((focusId: number | null) => {
        setMergeSource(null);
        setMergeWith(null);
        // The button that had the focus goes away. Keyboard users continue at the person.
        facesRef.current?.querySelector<HTMLElement>(`[data-person="${focusId}"]`)?.focus();
    }, []);

    // The menu button is gone while merging, so move the focus to the person beside it.
    // Without scrolling, which would put someone else under the pointer.
    useEffect(() => {
        if (!merging) return;
        const chip = facesRef.current?.querySelector(`[data-person="${mergeSource}"]`)?.closest('.face-chip');
        const beside = chip?.nextElementSibling ?? chip?.previousElementSibling;
        (beside?.querySelector<HTMLElement>('.face-chip-avatar')
            ?? facesRef.current?.querySelector<HTMLElement>('.face-notice button'))?.focus({ preventScroll: true });
    }, [merging, mergeSource]);

    // A merge must not wait, unseen, behind a closed panel.
    useEffect(() => {
        if (visible) return;
        setMergeSource(null);
        setMergeWith(null);
    }, [visible]);

    // Close context menu and merge mode on Escape
    useEffect(() => {
        const handler = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                setContextMenu(null);
                if (mergeSource !== null) endMerge(mergeSource);
                setEditingLabel(null);
            }
        };
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, [mergeSource, endMerge]);

    const handleMerge = (keptId: number) => {
        if (!mergePerson || !mergePartner) return;
        const goneId = keptId === mergePerson.id ? mergePartner.id : mergePerson.id;
        console.debug('[AIPanel] merging person', goneId, 'into', keptId);
        MergeFaceClusters(goneId, keptId).catch((err: unknown) =>
            console.warn('Merge failed:', err)
        ).finally(onPeopleChanged);
        endMerge(keptId);
    };

    const handleChipClick = useCallback((clusterId: number) => {
        if (merging) {
            if (clusterId === mergeSource) endMerge(mergeSource);
            else setMergeWith(clusterId);
            return;
        }

        onFilterByFace(faceFilter.includes(clusterId)
            ? faceFilter.filter(id => id !== clusterId)
            : [...faceFilter, clusterId]);
    }, [merging, mergeSource, endMerge, faceFilter, onFilterByFace]);

    const handleRename = useCallback((clusterId: number, newLabel: string) => {
        if (newLabel.trim()) {
            RenameFaceCluster(clusterId, newLabel.trim()).catch((err: unknown) =>
                console.warn('Rename failed:', err)
            ).finally(onPeopleChanged);
        }
        setEditingLabel(null);
    }, [onPeopleChanged]);

    const handleContextMenu = useCallback((e: React.MouseEvent, clusterId: number) => {
        e.preventDefault();
        setContextMenu({ x: e.clientX, y: e.clientY, clusterId });
    }, []);

    const handleMenuButton = useCallback((e: React.MouseEvent<HTMLButtonElement>, clusterId: number) => {
        e.stopPropagation(); // The chip around it filters by this person.
        const button = e.currentTarget.getBoundingClientRect();
        setContextMenu({ x: button.left, y: button.bottom + 4, clusterId });
    }, []);

    const handleHide = useCallback((clusterId: number, hidden: boolean) => {
        HideFaceCluster(clusterId, hidden).catch((err: unknown) =>
            console.warn('Hide failed:', err)
        ).finally(onPeopleChanged);
    }, [onPeopleChanged]);

    const handleCancel = useCallback(() => {
        CancelAIAnalysis().catch((err: unknown) => console.warn('Cancel failed:', err));
    }, []);

    const formatElapsed = (seconds: number): string => {
        const m = Math.floor(seconds / 60);
        const s = seconds % 60;
        return `${m}:${s.toString().padStart(2, '0')}`;
    };

    const menuPerson = clusters.find(c => c.id === contextMenu?.clusterId);

    const activeFilterCount = [sortByScore, minQuality > 0, hasFaces].filter(Boolean).length
        + faceFilter.length;

    const photoData = photoScore?.score;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const photoDetections: any[] = photoScore?.detections || [];

    // Suppress unused import warnings — icons used in JSX below
    void Sparkles; void Users; void Eye; void EyeOff;

    return (
        <div className={`ai-panel ${visible ? '' : 'collapsed'}`}>
            {/* Header */}
            <div className="ai-panel-header">
                <h3>AI Analysis</h3>
                <button className="btn icon-btn" onClick={onClose} title="Close AI Panel">
                    <X size={14} />
                </button>
            </div>

            <div className="ai-panel-content">
                {/* Analysis Status — always visible above tabs */}
                <div className="ai-section">
                    <div
                        className="ai-section-header"
                        onClick={() => setStatusOpen(!statusOpen)}
                        tabIndex={0}
                        onKeyDown={e => e.key === 'Enter' && setStatusOpen(!statusOpen)}
                        role="button"
                        aria-expanded={statusOpen}
                    >
                        <span className="ai-section-title">Status</span>
                        {statusOpen ? <ChevronDown size={14} style={{ color: 'var(--color-text-3)' }} /> : <ChevronRight size={14} style={{ color: 'var(--color-text-3)' }} />}
                    </div>
                    <div className="ai-section-body" style={{ maxHeight: statusOpen ? '200px' : '0px' }}>
                        <div className="ai-section-body-inner">
                            {isAnalyzing && analysisProgress ? (
                                <div className="ai-status-card">
                                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
                                        <span className="ai-status-dot ready" />
                                        <span style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-12)' }}>{providerName}</span>
                                    </div>
                                    <div style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)' }}>
                                        {analysisProgress.scored} / {analysisProgress.total} photos
                                        {' · '}{analysisProgress.phase}
                                    </div>
                                    <div className="ai-progress-bar">
                                        <div
                                            className="ai-progress-fill"
                                            style={{ width: `${(analysisProgress.scored / analysisProgress.total) * 100}%` }}
                                        />
                                    </div>
                                    <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 4 }}>
                                        <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)' }}>Elapsed: {formatElapsed(elapsed)}</span>
                                        <button
                                            onClick={handleCancel}
                                            style={{ background: 'none', border: 'none', color: 'var(--color-reject)', fontSize: 'var(--font-11)', cursor: 'pointer' }}
                                        >
                                            Cancel
                                        </button>
                                    </div>
                                </div>
                            ) : (
                                <div className="ai-status-card">
                                    <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                                        <span className={`ai-status-dot ${providerReady ? 'ready' : 'warning'}`} />
                                        {providerReady ? (
                                            <span style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-12)' }}>
                                                {providerName} — Ready
                                            </span>
                                        ) : (
                                            <button
                                                onClick={onOpenSettings}
                                                style={{
                                                    background: 'none', border: 'none', color: 'var(--color-text)',
                                                    fontSize: 'var(--font-12)', cursor: 'pointer', padding: 0,
                                                    textDecoration: 'underline',
                                                }}
                                            >
                                                Configure in Settings
                                            </button>
                                        )}
                                    </div>
                                </div>
                            )}
                        </div>
                    </div>
                </div>

                {/* Tab bar */}
                <div style={{
                    display: 'flex', borderBottom: '1px solid var(--color-line)',
                    margin: '4px 0 0',
                }}>
                    {(['scores', 'rankings', 'faces'] as TabId[]).map(tab => (
                        <button
                            key={tab}
                            onClick={() => setActiveTab(tab)}
                            style={{
                                flex: 1,
                                background: 'none',
                                border: 'none',
                                borderBottom: activeTab === tab ? '2px solid var(--color-primary)' : '2px solid transparent',
                                color: activeTab === tab ? 'var(--color-text)' : 'var(--color-text-3)',
                                fontSize: 'var(--font-11)',
                                fontWeight: activeTab === tab ? 600 : 400,
                                padding: '6px 4px',
                                cursor: 'pointer',
                                textTransform: 'capitalize',
                                transition: 'color 0.15s, border-color 0.15s',
                            }}
                        >
                            {tab === 'faces'
                                ? `Faces${clusters.length > 0 ? ` (${clusters.length})` : ''}`
                                : tab.charAt(0).toUpperCase() + tab.slice(1)}
                        </button>
                    ))}
                </div>

                {/* Tab: Scores */}
                {activeTab === 'scores' && (
                    <div>
                        {/* Stale VLM banner */}
                        {staleVLM && (
                            <div style={{
                                background: 'var(--color-surface)', border: '1px solid var(--color-star)',
                                borderRadius: 6, padding: '8px 12px', margin: '8px 0',
                                display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                            }}>
                                <span style={{ color: 'var(--color-star)', fontSize: 'var(--font-12)' }}>
                                    AI scores are outdated. Re-analyze for improved results.
                                </span>
                                <button
                                    onClick={() => {
                                        if (onReanalyze) {
                                            onReanalyze();
                                        }
                                        // TODO: trigger re-analysis if onReanalyze not provided
                                    }}
                                    style={{ color: 'var(--color-primary)', background: 'none', border: 'none', cursor: 'pointer', fontSize: 'var(--font-12)' }}
                                >
                                    Re-analyze
                                </button>
                            </div>
                        )}

                        {/* Selected Photo scores */}
                        <div className="ai-section" style={{ borderTop: 'none' }}>
                            <div className="ai-section-body" style={{ maxHeight: 'none' }}>
                                <div className="ai-section-body-inner">
                                    {!photoData ? (
                                        <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)' }}>
                                            {activePhotoPath ? 'Not analyzed' : 'No photo selected'}
                                        </span>
                                    ) : (
                                        <div className="ai-status-card">
                                            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 10 }}>
                                                <span style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-13)', fontWeight: 500 }}>AI Score</span>
                                                <span className={`ai-overall-score score-${scoreColor(photoData.overallScore * 100)}`}>
                                                    {Math.round(photoData.overallScore * 100)} / 100
                                                </span>
                                            </div>

                                            {/* Sub-score breakdown bars */}
                                            {photoData.aestheticScore > 0 && (
                                                <SubScoreBar
                                                    label="Aesthetic"
                                                    value={photoData.aestheticScore}
                                                    color="var(--color-ai)"
                                                />
                                            )}
                                            {photoData.compositionScore > 0 && (
                                                <SubScoreBar
                                                    label="Composition"
                                                    value={photoData.compositionScore}
                                                    color="var(--color-primary)"
                                                />
                                            )}
                                            <SubScoreBar
                                                label="Sharpness"
                                                value={photoData.sharpnessScore ?? 0}
                                                color="var(--color-text-2)"
                                            />
                                            {photoData.faceCount > 0 && (
                                                <SubScoreBar
                                                    label="Face Quality"
                                                    value={photoData.bestFaceSharpness ?? 0}
                                                    color="var(--color-star)"
                                                />
                                            )}

                                            {photoDetections.length > 0 && (
                                                <>
                                                    {/* Best face detection metrics */}
                                                    {(() => {
                                                        // eslint-disable-next-line @typescript-eslint/no-explicit-any
                                                        const best = photoDetections.reduce((a: any, b: any) =>
                                                            (a.eyeSharpness || 0) > (b.eyeSharpness || 0) ? a : b
                                                        );
                                                        const expr = Math.round((best.expression || 0) * 100);
                                                        return (
                                                            <>
                                                                {expr > 0 && (
                                                                    <div className="ai-score-bar-container">
                                                                        <span className="ai-score-label">Expression</span>
                                                                        <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                                                                            <div className="ai-score-bar">
                                                                                <div className={`ai-score-bar-fill bar-${scoreColor(expr)}`} style={{ width: `${expr}%` }} />
                                                                            </div>
                                                                            <span className={`ai-score-value score-${scoreColor(expr)}`}>{expr}</span>
                                                                        </div>
                                                                    </div>
                                                                )}
                                                            </>
                                                        );
                                                    })()}
                                                </>
                                            )}

                                            <div className="ai-score-bar-container" style={{ marginTop: 6 }}>
                                                <span className="ai-score-label">Faces</span>
                                                <span className="ai-score-value" style={{ color: 'var(--color-text-2)' }}>
                                                    {photoData.faceCount} detected
                                                </span>
                                            </div>

                                            {/* VLM section */}
                                            {vlmScore && (
                                                <div style={{ marginTop: 10, borderTop: '1px solid var(--color-line)', paddingTop: 8 }}>
                                                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6 }}>
                                                        <span style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-12)', fontWeight: 500 }}>AI Analysis</span>
                                                        {vlmScore.sceneType && (
                                                            <span style={{
                                                                background: 'var(--color-raised)', color: 'var(--color-ai)',
                                                                fontSize: 'var(--font-11)', padding: '1px 6px',
                                                                borderRadius: 10, fontWeight: 500,
                                                            }}>
                                                                {vlmScore.sceneType}
                                                            </span>
                                                        )}
                                                    </div>
                                                    {vlmScore.explanation && (
                                                        <p style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)', margin: '6px 0 0', lineHeight: 1.4 }}>
                                                            {vlmScore.explanation}
                                                        </p>
                                                    )}
                                                    {vlmScore.issues && (() => {
                                                        let parsed: string[] = [];
                                                        try {
                                                            parsed = JSON.parse(vlmScore.issues) as string[];
                                                        } catch {
                                                            if (typeof vlmScore.issues === 'string' && vlmScore.issues.trim()) {
                                                                parsed = [vlmScore.issues];
                                                            }
                                                        }
                                                        return parsed.length > 0 ? (
                                                            <ul style={{ margin: '4px 0 0', padding: '0 0 0 14px' }}>
                                                                {parsed.map((issue, i) => (
                                                                    <li key={i} style={{ color: 'var(--color-star)', fontSize: 'var(--font-11)', marginBottom: 2 }}>
                                                                        {issue}
                                                                    </li>
                                                                ))}
                                                            </ul>
                                                        ) : null;
                                                    })()}
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>
                            </div>
                        </div>

                        {/* Sort & Filter — remains in Scores tab */}
                        <div className="ai-section">
                            <div
                                className="ai-section-header"
                                onClick={() => setFilterOpen(!filterOpen)}
                                tabIndex={0}
                                onKeyDown={e => e.key === 'Enter' && setFilterOpen(!filterOpen)}
                                role="button"
                                aria-expanded={filterOpen}
                            >
                                <span className="ai-section-title">
                                    Sort & Filter{activeFilterCount > 0 ? ` (${activeFilterCount} active)` : ''}
                                </span>
                                {filterOpen ? <ChevronDown size={14} style={{ color: 'var(--color-text-3)' }} /> : <ChevronRight size={14} style={{ color: 'var(--color-text-3)' }} />}
                            </div>
                            <div className="ai-section-body" style={{ maxHeight: filterOpen ? '300px' : '0px' }}>
                                <div className="ai-section-body-inner">
                                    <div className="ai-status-card">
                                        {/* Sort by AI Score toggle */}
                                        <div className="ai-filter-row">
                                            <span className="ai-filter-label">Sort by AI Score</span>
                                            <label style={{ position: 'relative', display: 'inline-block', width: 36, height: 20, flexShrink: 0 }}>
                                                <input
                                                    type="checkbox"
                                                    checked={sortByScore}
                                                    onChange={e => { setSortByScore(e.target.checked); onSortByScore(e.target.checked); }}
                                                    style={{ opacity: 0, width: 0, height: 0 }}
                                                />
                                                <span style={{
                                                    position: 'absolute', cursor: 'pointer', top: 0, left: 0, right: 0, bottom: 0,
                                                    backgroundColor: sortByScore ? 'var(--color-primary)' : 'var(--color-control-line)', borderRadius: 10, transition: 'background-color 0.2s',
                                                }} />
                                                <span style={{
                                                    position: 'absolute', height: 16, width: 16,
                                                    left: sortByScore ? 18 : 2, top: 2,
                                                    backgroundColor: sortByScore ? 'var(--color-on-primary)' : 'var(--color-text)',
                                                    borderRadius: '50%', transition: 'left 0.2s, background-color 0.2s',
                                                }} />
                                            </label>
                                        </div>

                                        {/* Min quality slider */}
                                        <div style={{ marginTop: 8 }}>
                                            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
                                                <span className="ai-filter-label">Min quality</span>
                                                <span style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-11)' }}>{minQuality}%</span>
                                            </div>
                                            <input
                                                type="range" min={0} max={100} value={minQuality}
                                                onChange={e => { setMinQuality(+e.target.value); onMinQuality(+e.target.value); }}
                                                style={{ width: '100%' }}
                                            />
                                        </div>

                                        {/* Has faces checkbox */}
                                        <div className="ai-filter-row" style={{ marginTop: 4 }}>
                                            <span className="ai-filter-label">Has faces</span>
                                            <input
                                                type="checkbox" checked={hasFaces}
                                                onChange={e => { setHasFaces(e.target.checked); onHasFacesFilter(e.target.checked); }}
                                            />
                                        </div>

                                        {/* Reset */}
                                        {activeFilterCount > 0 && (
                                            <button
                                                onClick={() => {
                                                    setSortByScore(false); onSortByScore(false);
                                                    setMinQuality(0); onMinQuality(0);
                                                    setHasFaces(false); onHasFacesFilter(false);
                                                    onFilterByFace([]);
                                                }}
                                                style={{ background: 'none', border: 'none', color: 'var(--color-ai)', fontSize: 'var(--font-11)', cursor: 'pointer', marginTop: 6 }}
                                            >
                                                Reset all filters
                                            </button>
                                        )}
                                    </div>
                                </div>
                            </div>
                        </div>
                    </div>
                )}

                {/* Tab: Rankings */}
                {activeTab === 'rankings' && (
                    <div className="ai-section" style={{ borderTop: 'none' }}>
                        <div className="ai-section-body" style={{ maxHeight: 'none' }}>
                            <div className="ai-section-body-inner">
                                {rankings.length === 0 ? (
                                    <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)' }}>
                                        No rankings yet. Run AI analysis to compare photos.
                                    </span>
                                ) : (
                                    rankings.map((group, gi) => (
                                        <div key={gi} style={{ marginBottom: 12 }}>
                                            <div style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-12)', fontWeight: 500, marginBottom: 2 }}>
                                                {group.groupLabel}
                                            </div>
                                            {group.explanation && (
                                                <p style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)', margin: '0 0 6px', lineHeight: 1.4 }}>
                                                    {group.explanation}
                                                </p>
                                            )}
                                            {/* eslint-disable-next-line @typescript-eslint/no-explicit-any */}
                                            {(group.rankings as any[]).map((item: any, ri: number) => {
                                                const filename = typeof item.photoPath === 'string'
                                                    ? baseName(item.photoPath)
                                                    : '';
                                                const medalColor =
                                                    item.rank === 1 ? 'var(--color-star)' :
                                                    item.rank === 2 ? 'var(--color-text-2)' :
                                                    item.rank === 3 ? 'var(--color-text-3)' : 'var(--color-control-line)';
                                                return (
                                                    <div key={ri} style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
                                                        <span style={{
                                                            width: 20, height: 20, borderRadius: '50%',
                                                            background: medalColor, color: 'var(--color-on-primary)',
                                                            fontSize: 'var(--font-11)', fontWeight: 700,
                                                            display: 'flex', alignItems: 'center', justifyContent: 'center',
                                                            flexShrink: 0,
                                                        }}>
                                                            {item.rank}
                                                        </span>
                                                        <div style={{ flex: 1, overflow: 'hidden' }}>
                                                            <div style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-11)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                                                {filename}
                                                            </div>
                                                            {item.notes && (
                                                                <div style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)', marginTop: 1 }}>
                                                                    {item.notes}
                                                                </div>
                                                            )}
                                                        </div>
                                                        {item.relativeScore != null && (
                                                            <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)', flexShrink: 0 }}>
                                                                {Math.round(item.relativeScore * 100)}
                                                            </span>
                                                        )}
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    ))
                                )}
                            </div>
                        </div>
                    </div>
                )}

                {/* Tab: Faces */}
                {activeTab === 'faces' && (
                    <div className="ai-section" style={{ borderTop: 'none' }} ref={facesRef}>
                        {/* One row of a fixed height, so that the people below never move from
                            under the pointer when a merge starts or a filter is set. */}
                        <div className="face-notice">
                            {mergePerson ? (
                                <>
                                    <span role="status">Choose who to merge with {mergePerson.label}</span>
                                    <button onClick={() => endMerge(mergePerson.id)}>Cancel</button>
                                </>
                            ) : faceFilter.length > 0 && (
                                <button onClick={() => { onFilterByFace([]); }}>Clear filter</button>
                            )}
                        </div>
                        <div className="ai-section-body" style={{ maxHeight: 'none' }}>
                            <div className="ai-section-body-inner">
                                {isAnalyzing && clusters.length === 0 ? (
                                    <div style={{ display: 'flex', gap: 8 }}>
                                        {[1, 2, 3].map(i => (
                                            <div key={i} className="ai-skeleton" style={{ width: 36, height: 36, borderRadius: '50%' }} />
                                        ))}
                                    </div>
                                ) : clusters.length === 0 ? (
                                    <span style={{ color: 'var(--color-text-3)', fontSize: 'var(--font-11)' }}>
                                        {hiddenPeople.length > 0 ? 'Everyone found is hidden' : 'No people detected'}
                                    </span>
                                ) : (
                                    <div className="face-chips">
                                        {clusters.map((cluster, index) => (
                                            <div
                                                key={cluster.id}
                                                className={`face-chip ${faceFilter.includes(cluster.id) ? 'active' : ''} ${merging && mergeSource !== cluster.id ? 'merge-target' : ''}`}
                                                onClick={() => handleChipClick(cluster.id)}
                                                onContextMenu={e => handleContextMenu(e, cluster.id)}
                                                style={{ animationDelay: `${index * 30}ms` }}
                                            >
                                                {/* A real button for the keyboard. Its click reaches the chip. */}
                                                <button
                                                    className="face-chip-avatar"
                                                    data-person={cluster.id}
                                                    aria-label={merging && mergeSource !== cluster.id
                                                        ? `Merge with ${cluster.label}` : `Filter by ${cluster.label}`}
                                                    aria-pressed={merging ? undefined : faceFilter.includes(cluster.id)}
                                                >
                                                    <PersonPicture person={cluster} />
                                                </button>
                                                <span className="face-chip-count">{cluster.count}</span>
                                                {!merging && (
                                                    <button
                                                        className="face-chip-menu"
                                                        title="Rename, merge or hide"
                                                        aria-label={`Rename, merge or hide ${cluster.label}`}
                                                        aria-haspopup="menu"
                                                        onClick={e => handleMenuButton(e, cluster.id)}
                                                    >
                                                        <MoreHorizontal size={12} />
                                                    </button>
                                                )}
                                                {editingLabel === cluster.id ? (
                                                    <input
                                                        className="face-chip-label-input"
                                                        value={editValue}
                                                        onChange={e => setEditValue(e.target.value)}
                                                        onKeyDown={e => {
                                                            if (e.key === 'Enter') handleRename(cluster.id, editValue);
                                                            if (e.key === 'Escape') setEditingLabel(null);
                                                        }}
                                                        onBlur={() => handleRename(cluster.id, editValue)}
                                                        autoFocus
                                                    />
                                                ) : (
                                                    <span
                                                        className="face-chip-label"
                                                        onClick={e => {
                                                            if (merging) return; // The chip merges.
                                                            e.stopPropagation();
                                                            setEditingLabel(cluster.id);
                                                            setEditValue(cluster.label);
                                                        }}
                                                    >
                                                        {cluster.label}
                                                    </span>
                                                )}
                                            </div>
                                        ))}
                                    </div>
                                )}
                                {hiddenPeople.length > 0 && (
                                    <div className="hidden-people">
                                        <button aria-expanded={showHidden} onClick={() => setShowHidden(!showHidden)}>
                                            {showHidden ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                                            Hidden people ({hiddenPeople.length})
                                        </button>
                                        {showHidden && (
                                            <ul>
                                                {hiddenPeople.map(person => (
                                                    <li key={person.id}>
                                                        <div className="hidden-picture"><PersonPicture person={person} /></div>
                                                        <span>{person.label}</span>
                                                        <button
                                                            aria-label={`Show ${person.label} again`}
                                                            onClick={() => handleHide(person.id, false)}
                                                        >
                                                            Show again
                                                        </button>
                                                    </li>
                                                ))}
                                            </ul>
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                )}
            </div>

            {/* Error announcement for screen readers */}
            <div className="ai-sr-only" aria-live="polite" id="ai-error-announce" />

            {visible && menuPerson && contextMenu && (
                <PersonMenu
                    key={menuPerson.id}
                    x={contextMenu.x}
                    y={contextMenu.y}
                    label={menuPerson.label}
                    onRename={() => { setEditingLabel(menuPerson.id); setEditValue(menuPerson.label); }}
                    onMerge={() => { setMergeSource(menuPerson.id); setMergeWith(null); }}
                    onHide={() => handleHide(menuPerson.id, true)}
                    onClose={closeContextMenu}
                />
            )}

            {visible && mergePerson && mergePartner && (
                <MergePeopleModal
                    first={mergePerson}
                    second={mergePartner}
                    choices={mergeChoices}
                    onMerge={handleMerge}
                    onCancel={() => endMerge(mergePerson.id)}
                />
            )}
        </div>
    );
}
