import { useState, useRef, useEffect, useCallback } from 'react';
import { ChevronDown, ChevronRight, MoreHorizontal } from 'lucide-react';
import {
    GetVLMRankingsForFolder,
    RenameFaceCluster,
    MergeFaceClusters,
    HideFaceCluster,
} from '../../wailsjs/go/app/App';
import type { storage } from '../../wailsjs/go/models';
import { baseName } from '../paths';
import { MergePeopleModal } from './MergePeopleModal';
import { PersonMenu } from './PersonMenu';
import { PersonPicture } from './PersonPicture';
import './AIPanel.css';

type TabId = 'faces' | 'rankings';

interface AIClusterData {
    id: number;
    label: string;
    count: number;
    thumbnail: string;
}

interface Props {
    visible: boolean;
    currentDir: string;
    isAnalyzing: boolean;
    clusters: AIClusterData[];
    hiddenPeople: AIClusterData[];
    /** Rankings are read again when the scores change. */
    aiScores: Record<string, { score: number; faceCount: number }>;
    faceFilter: number[];
    onFilterByFace: (clusterIds: number[]) => void;
    /** Called after renaming, merging or hiding a person. Also after a failure,
     *  because the list shown is then likely out of date. */
    onPeopleChanged: () => void;
}

/** Reports whether the analysis chose the name, as opposed to the user. */
const isAutoNamed = (label: string) => /^Person \d+$/.test(label);

export default function AIPanel({
    visible, currentDir, isAnalyzing, clusters, hiddenPeople, aiScores, faceFilter, onFilterByFace, onPeopleChanged,
}: Props) {
    const [activeTab, setActiveTab] = useState<TabId>('faces');

    // Face chip state
    const [editingLabel, setEditingLabel] = useState<number | null>(null);
    const [editValue, setEditValue] = useState('');
    // The person whose menu started a merge, and then the one chosen to merge with.
    const [mergeSource, setMergeSource] = useState<number | null>(null);
    const [mergeWith, setMergeWith] = useState<number | null>(null);
    const facesRef = useRef<HTMLDivElement>(null);
    const [showHidden, setShowHidden] = useState(false);
    const [contextMenu, setContextMenu] = useState<{ x: number; y: number; clusterId: number } | null>(null);

    const [rankings, setRankings] = useState<storage.VLMRankingGroupRow[]>([]);

    // Rankings carry the names of the people, so they change along with them.
    const visiblePeople = clusters.map(c => `${c.id}:${c.label}`).join('\n');

    // Load rankings when the panel is on screen.
    useEffect(() => {
        if (!visible || !currentDir) return;
        let cancelled = false;
        (async () => {
            try {
                const result = await GetVLMRankingsForFolder(currentDir);
                if (!cancelled) setRankings(Array.isArray(result) ? result : []);
            } catch (err) {
                console.warn('[AIPanel] Failed to get VLM rankings:', err);
                if (!cancelled) setRankings([]);
            }
        })();
        return () => { cancelled = true; };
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

    const menuPerson = clusters.find(c => c.id === contextMenu?.clusterId);

    return (
        <div className={`ai-panel ${visible ? '' : 'collapsed'}`}>
            <div className="ai-panel-content">
                {/* Tab bar */}
                <div style={{
                    display: 'flex', borderBottom: '1px solid var(--color-line)',
                    margin: '4px 0 0',
                }}>
                    {(['faces', 'rankings'] as TabId[]).map(tab => (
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
                                            {(group.rankings ?? []).map((item, ri) => {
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
