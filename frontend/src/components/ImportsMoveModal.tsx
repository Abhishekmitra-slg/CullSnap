import { useCallback, useEffect, useState } from 'react';
import { FolderInput } from 'lucide-react';
import { CancelImportsMove, DismissImportsMoveNotice, GetImportsMove, MoveImports } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';

interface ImportsMoveModalProps {
    onShowFolder: (dir: string) => void;
    /** Called after "Move now", with the folders that have a new place. */
    onMoved: (moves: app.ImportsFolderMove[]) => void;
}

const formatBytes = (bytes: number) => {
    if (!bytes) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    return `${(bytes / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
};

/** Tells the user about the move of earlier imports out of the cache folder, and asks before copying. */
export function ImportsMoveModal({ onShowFolder, onMoved }: ImportsMoveModalProps) {
    const [status, setStatus] = useState<app.ImportsMoveStatus | null>(null);
    const [moving, setMoving] = useState(false);
    const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [later, setLater] = useState(false);

    const load = useCallback(async () => {
        try {
            setStatus((await GetImportsMove()) ?? null);
        } catch (e) {
            console.error('[imports-move] failed to load:', e);
        }
    }, []);

    useEffect(() => {
        void load();
        return EventsOn('app-ready', () => { void load(); });
    }, [load]);

    useEffect(() => EventsOn('imports-move-progress', (data: { done: number; total: number }) => setProgress(data)), []);

    useEffect(() => EventsOn('imports-moved', (data: { moved: app.ImportsFolderMove[] }) => {
        if (data?.moved?.length) onMoved(data.moved);
        void load(); // also ends the progress view of a window that was reloaded
    }), [load, onMoved]);

    const move = async () => {
        setMoving(true);
        setProgress(null);
        setError(null);
        try {
            await MoveImports();
        } catch (e) {
            console.error('[imports-move] failed:', e);
            setError(String(e));
        }
        await load();
        setMoving(false);
    };

    const cancel = () => {
        CancelImportsMove().catch(e => console.error('[imports-move] failed to cancel:', e));
    };

    const dismissNotice = async () => {
        try {
            await DismissImportsMoveNotice();
        } catch (e) {
            console.error('[imports-move] failed to dismiss:', e);
        }
        setStatus(prev => prev && app.ImportsMoveStatus.createFrom({ ...prev, moved: [] }));
    };

    if (!status) return null;

    const running = moving || status.running;
    const moved = status.moved?.length ?? 0;
    const pending = status.pendingPhotos ?? 0;
    const problems = [...(error ? [error] : []), ...(status.problems ?? [])];

    // A running copy comes first, then the notice, then the question.
    const view = running ? 'running' : moved > 0 ? 'notice' : later ? null : pending > 0 ? 'pending' : problems.length > 0 ? 'problems' : null;
    if (!view) return null;

    const percent = progress && progress.total > 0 ? Math.min(100, Math.round((progress.done / progress.total) * 100)) : 0;

    return (
        <div className="settings-overlay">
            <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-labelledby="imports-move-title" style={{ maxWidth: 520 }}>
                <div className="settings-header">
                    <h2 id="imports-move-title" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <FolderInput size={18} />
                        Imported Photos
                    </h2>
                </div>
                <div style={{ padding: 16, fontSize: '0.85rem', color: 'var(--text-primary)', wordBreak: 'break-word' }}>
                    {view === 'notice' && (
                        <p>Your imported photos are now in {status.targetDir}, with their ratings and selections.</p>
                    )}
                    {view === 'pending' && (
                        <p>
                            {pending} {pending === 1 ? 'photo' : 'photos'} ({formatBytes(status.pendingBytes)}) from earlier imports {pending === 1 ? 'is' : 'are'} still
                            in a cache folder that the system may empty. Move {pending === 1 ? 'it' : 'them'} to {status.targetDir}?
                        </p>
                    )}
                    {view === 'pending' && status.syncProvider && (
                        <p style={{ color: '#d4a017' }}>
                            That folder syncs to {status.syncProvider}, which will upload the photos. You can choose another folder in Settings first.
                        </p>
                    )}
                    {view === 'running' && (
                        <>
                            <p>Moving your photos to {status.targetDir}…</p>
                            <div
                                className="progress-bar-container-large"
                                role="progressbar"
                                aria-label="Moving photos"
                                aria-valuemin={0}
                                aria-valuemax={100}
                                aria-valuenow={percent}
                            >
                                <div className="progress-bar-fill-large" style={{ width: `${percent}%` }} />
                            </div>
                        </>
                    )}
                    {!running && problems.length > 0 && (
                        <div role="alert" style={{ color: '#f87171', fontSize: '0.75rem', marginTop: 8, maxHeight: 160, overflowY: 'auto' }}>
                            {problems.map((problem, i) => <div key={i}>{problem}</div>)}
                        </div>
                    )}
                    <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 16 }}>
                        {view === 'notice' && (
                            <>
                                <button className="btn outline" onClick={() => onShowFolder(status.targetDir)}>Show in folder</button>
                                <button className="btn btn-gradient" onClick={dismissNotice}>OK</button>
                            </>
                        )}
                        {view === 'pending' && (
                            <>
                                <button className="btn outline" onClick={() => setLater(true)}>Later</button>
                                <button className="btn btn-gradient" onClick={move}>Move now</button>
                            </>
                        )}
                        {view === 'running' && <button className="btn outline" onClick={cancel}>Cancel</button>}
                        {view === 'problems' && <button className="btn btn-gradient" onClick={() => setLater(true)}>Close</button>}
                    </div>
                </div>
            </div>
        </div>
    );
}
