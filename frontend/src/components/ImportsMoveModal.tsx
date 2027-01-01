import { useCallback, useEffect, useState } from 'react';
import { FolderInput } from 'lucide-react';
import { CancelImportsMove, DismissImportsMoveNotice, GetImportsMove, MoveImports } from '../../wailsjs/go/app/App';
import {ImportsMoveStatus, type ImportsFolderMove} from '../backend';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import styles from './ImportsMoveModal.module.css';

interface ImportsMoveModalProps {
    onShowFolder: (dir: string) => void;
    /** Called after "Move now", with the folders that have a new place. */
    onMoved: (moves: ImportsFolderMove[]) => void;
}

const formatBytes = (bytes: number) => {
    if (!bytes) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    return `${(bytes / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
};

/** Tells the user about the move of earlier imports out of the cache folder, and asks before copying. */
export function ImportsMoveModal({ onShowFolder, onMoved }: ImportsMoveModalProps) {
    const [status, setStatus] = useState<ImportsMoveStatus | null>(null);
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

    useEffect(() => { void load(); }, [load]);
    useBackendEvent('app-ready', () => { void load(); });

    useBackendEvent('imports-move-progress', (data: { done: number; total: number }) => setProgress(data));

    useBackendEvent('imports-moved', (data: { moved: ImportsFolderMove[] }) => {
        if (data?.moved?.length) onMoved(data.moved);
        void load(); // also ends the progress view of a window that was reloaded
    });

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
        setStatus(prev => prev && ImportsMoveStatus.createFrom({ ...prev, moved: [] }));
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
        <Dialog
            guide="devices"
            title="Imported photos"
            icon={<FolderInput size={18} />}
            // Only the buttons of each view answer, and a running copy must not be left.
            dismissible={false}
            onClose={() => setLater(true)}
            footer={
                <>
                    {view === 'notice' && (
                        <>
                            <Button onClick={() => onShowFolder(status.targetDir)}>Show in folder</Button>
                            <Button kind="primary" onClick={dismissNotice}>OK</Button>
                        </>
                    )}
                    {view === 'pending' && (
                        <>
                            <Button onClick={() => setLater(true)}>Later</Button>
                            <Button kind="primary" onClick={move}>Move now</Button>
                        </>
                    )}
                    {view === 'running' && <Button onClick={cancel}>Cancel</Button>}
                    {view === 'problems' && <Button kind="primary" onClick={() => setLater(true)}>Close</Button>}
                </>
            }
        >
            <div className={styles.content}>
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
                    <p className={styles.sync}>
                        That folder syncs to {status.syncProvider}, which will upload the photos. You can choose another folder in Settings first.
                    </p>
                )}
                {view === 'running' && (
                    <>
                        <p>Moving your photos to {status.targetDir}…</p>
                        <div
                            className={styles.track}
                            role="progressbar"
                            aria-label="Moving photos"
                            aria-valuemin={0}
                            aria-valuemax={100}
                            aria-valuenow={percent}
                        >
                            <div className={styles.fill} style={{ width: `${percent}%` }} />
                        </div>
                    </>
                )}
                {!running && problems.length > 0 && (
                    <div role="alert" className={styles.problems}>
                        {problems.map((problem, i) => <div key={i}>{problem}</div>)}
                    </div>
                )}
            </div>
        </Dialog>
    );
}
