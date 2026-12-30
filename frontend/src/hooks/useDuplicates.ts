import { useEffect, useRef, useState } from 'react';
import {
    CancelDeduplicate, CheckDedupStatus, FindDuplicates, MoveDuplicates, UndoDuplicateMove,
} from '../../wailsjs/go/app/App';
import { app, model } from '../../wailsjs/go/models';
import type { ActivePhoto } from './useActivePhoto';
import { useBackendEvent } from './useBackendEvent';
import type { Folder, FolderLoad } from './useFolder';

/** How far a duplicate operation is. */
export interface DuplicateProgress {
    current: number;
    total: number;
    message: string;
}

/** Finding, moving and restoring the duplicates of the open folder. */
export interface Duplicates {
    /** Photos that were moved aside, one list per move. */
    groups: model.Photo[][];
    completed: boolean;
    undoCount: number;
    /** What was found and waits for the user's confirmation. */
    plan: app.DuplicateGroup[] | null;
    notComparedNote: string;
    notice: string | null;
    isRunning: boolean;
    progress: DuplicateProgress | null;
    elapsed: string;
    timeLeft: string | null;
    dismissNotice: () => void;
    /** Loads what an earlier visit to the folder left behind. */
    restore: (load: FolderLoad) => Promise<void>;
    find: () => Promise<void> | undefined;
    confirmMove: () => Promise<void> | undefined;
    cancelPlan: () => void;
    /** Puts the last moved files back, then reads the folder again. */
    undo: (reload: (dir: string) => Promise<void>) => Promise<void> | undefined;
    cancel: () => void;
}

function timeLeftText(seconds: number): string {
    if (seconds < 60) return `~${Math.ceil(seconds)}s remaining`;
    return `~${Math.floor(seconds / 60)}m ${Math.ceil(seconds % 60)}s remaining`;
}

/** Holds the state of the duplicate operations. */
export function useDuplicates(folder: Folder, active: ActivePhoto): Duplicates {
    const [groups, setGroups] = useState<model.Photo[][]>([]);
    const [completed, setCompleted] = useState(false);
    const [undoCount, setUndoCount] = useState(0);
    const [plan, setPlan] = useState<app.DuplicateGroup[] | null>(null);
    const [notComparedNote, setNotComparedNote] = useState('');
    const [notice, setNotice] = useState<string | null>(null);
    const [isRunning, setIsRunning] = useState(false);
    const [progress, setProgress] = useState<DuplicateProgress | null>(null);
    const [elapsed, setElapsed] = useState('');
    const [timeLeft, setTimeLeft] = useState<string | null>(null);
    const phaseStartRef = useRef<{ time: number; message: string } | null>(null);

    useBackendEvent('dedupe-progress', (data: DuplicateProgress) => {
        setProgress(data);

        // Track phase changes for the time left
        if (!phaseStartRef.current || phaseStartRef.current.message !== data.message) {
            phaseStartRef.current = { time: Date.now(), message: data.message };
            setTimeLeft(null);
        } else if (data.current > 0 && data.total > 0) {
            const seconds = (Date.now() - phaseStartRef.current.time) / 1000;
            const itemsPerSec = data.current / seconds;
            const remaining = data.total - data.current;
            setTimeLeft(itemsPerSec > 0 && remaining > 0 ? timeLeftText(remaining / itemsPerSec) : null);
        }
    });

    // Track elapsed time while an operation runs
    useEffect(() => {
        if (!isRunning) {
            setElapsed('');
            return;
        }
        const startTime = Date.now();
        const interval = setInterval(() => {
            const secs = Math.floor((Date.now() - startTime) / 1000);
            setElapsed(secs < 60 ? `${secs}s elapsed` : `${Math.floor(secs / 60)}m ${secs % 60}s elapsed`);
        }, 1000);
        return () => clearInterval(interval);
    }, [isRunning]);

    const restore = async (load: FolderLoad) => {
        setGroups([]);
        setCompleted(false);
        setPlan(null);
        setUndoCount(0);
        try {
            const status = await CheckDedupStatus(load.dir);
            if (load.isStale()) return;
            setUndoCount(status?.undoCount || 0);
            if (status && status.hasDuplicates && status.duplicates) {
                setGroups([status.duplicates]);
                setCompleted(true);
            }
        } catch (e) {
            // No earlier results, that's fine
            console.debug('[duplicates] no saved status:', e);
        }
    };

    // Runs one operation behind the progress overlay. Failures go to an in-app
    // notice because alert() does nothing in the macOS webview.
    const run = async (failureLabel: string, operation: () => Promise<void>) => {
        setIsRunning(true);
        setProgress(null);
        setNotice(null);
        try {
            await operation();
        } catch (e) {
            console.error(`[duplicates] ${failureLabel}:`, e);
            if (!String(e).includes('context canceled')) {
                setNotice(`${failureLabel}: ${e}`);
            }
        } finally {
            setIsRunning(false);
            setProgress(null);
            setTimeLeft(null);
            phaseStartRef.current = null;
        }
    };

    const find = () => {
        const { dir } = folder;
        if (!dir) return;
        return run('Finding duplicates failed', async () => {
            const result = await FindDuplicates(dir, 8);
            // Show photos by date taken. Files that were not compared, such as videos, go last.
            const order = new Map((result.uniquePhotos || []).map((p, i) => [p.Path, i]));
            const rank = (p: model.Photo) => order.get(p.Path) ?? order.size;
            folder.update(list => [...list].sort((a, b) => rank(a) - rank(b)));

            const skipped = result.notCompared;
            const note = skipped > 0 ? `${skipped} photo${skipped !== 1 ? 's' : ''} could not be compared.` : '';
            setNotComparedNote(note);
            if (result.duplicateGroups && result.duplicateGroups.length > 0) {
                setPlan(result.duplicateGroups);
            } else {
                setNotice(`No duplicates found. No files were moved. ${note}`.trim());
            }
        });
    };

    const confirmMove = () => {
        if (!plan) return;
        const shots = plan.flatMap(g => g.duplicates);
        const planned = shots.flatMap(shot => shot.files);
        // Everything the dialog listed, including the edit files that go with a photo.
        const paths = shots.flatMap(shot => [...shot.files.map(f => f.Path), ...shot.sidecars]);
        setPlan(null);
        return run('Moving duplicates failed', async () => {
            const result = await MoveDuplicates(folder.dir, paths);
            const newPaths = new Map(result.moved.map(m => [m.originalPath, m.movedPath]));
            const movedPhotos = planned
                .filter(p => newPaths.has(p.Path))
                .map(p => model.Photo.createFrom({ ...p, Path: newPaths.get(p.Path) }));

            if (result.moved.length > 0) setUndoCount(result.moved.length);
            if (movedPhotos.length > 0) {
                const remaining = folder.photos.filter(p => !newPaths.has(p.Path));
                folder.update(list => list.filter(p => !newPaths.has(p.Path)));
                setGroups(prev => [...prev, movedPhotos]);
                setCompleted(true);
                if (newPaths.has(active.path)) active.show(remaining[0] ?? null);
            }

            const parts = [`Moved ${result.moved.length} of ${paths.length} files.`];
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be moved: ${result.errors[0]}`);
            if (result.moved.length > 0) parts.push('Use Undo Last Move in the sidebar to put them back.');
            setNotice(parts.join(' '));
        });
    };

    const undo = (reload: (dir: string) => Promise<void>) => {
        const { dir } = folder;
        if (!dir) return;
        return run('Undo failed', async () => {
            const result = await UndoDuplicateMove(dir);
            // Not awaited: the reload also builds thumbnails, which should not hold up the overlay.
            void reload(dir);

            const parts = [`Restored ${result.restored} file${result.restored !== 1 ? 's' : ''}.`];
            if (result.renamed.length > 0) parts.push(`${result.renamed.length} got a new name because the original name was taken.`);
            if (result.missing.length > 0) parts.push(`${result.missing.length} were no longer in the duplicates folder.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be restored: ${result.errors[0]}`);
            setNotice(parts.join(' '));
        });
    };

    // The running operation ends by itself and cleans up then.
    const cancel = () => {
        CancelDeduplicate().catch(e => console.error('[duplicates] failed to cancel:', e));
    };

    return {
        groups, completed, undoCount, plan, notComparedNote, notice, isRunning, progress, elapsed, timeLeft,
        dismissNotice: () => setNotice(null),
        restore, find, confirmMove, cancelPlan: () => setPlan(null), undo, cancel,
    };
}
