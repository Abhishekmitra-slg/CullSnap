import { useLayoutEffect, useRef, useState } from 'react';
import {
    CheckDedupStatus, FindDuplicates, MoveDuplicates, UndoDuplicateMove,
} from '../../wailsjs/go/app/App';
import { app, model } from '../../wailsjs/go/models';
import type { ActivePhoto } from './useActivePhoto';
import type { Folder, FolderLoad } from './useFolder';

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
    /** The result of a search of a folder that is no longer open. It shows when the folder is opened. */
    waiting: { dir: string; groups: number } | null;
    dismissNotice: () => void;
    /** Loads what an earlier visit to the folder left behind. */
    restore: (load: FolderLoad) => Promise<void>;
    find: () => Promise<void> | undefined;
    confirmMove: () => Promise<void> | undefined;
    cancelPlan: () => void;
    /** Puts the last moved files back, then reads the folder again. */
    undo: (reload: (dir: string) => Promise<void>) => Promise<void> | undefined;
}

// The photo that becomes current when the current one is moved away: the next one
// that stays, or the one before it.
function successor(photos: model.Photo[], path: string, gone: Map<string, unknown>): model.Photo | null {
    const at = photos.findIndex(p => p.Path === path);
    const stays = (p: model.Photo) => !gone.has(p.Path);
    return photos.slice(at + 1).find(stays) ?? photos.slice(0, Math.max(at, 0)).reverse().find(stays) ?? null;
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
    const [waiting, setWaiting] = useState<{ dir: string; plan: app.DuplicateGroup[]; note: string } | null>(null);
    const waitingRef = useRef(waiting);
    // Work ends long after it started, when another folder may be open and the
    // person has moved on, so it asks for what is current then.
    const now = useRef({ folder, active });
    useLayoutEffect(() => {
        now.current = { folder, active };
        waitingRef.current = waiting;
    });

    const restore = async (load: FolderLoad) => {
        setGroups([]);
        setCompleted(false);
        setPlan(null);
        setUndoCount(0);
        const found = waitingRef.current;
        if (found && found.dir === load.dir) {
            setWaiting(null);
            setNotComparedNote(found.note);
            setPlan(found.plan);
        }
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

    // Runs one operation. Its progress shows in the list of jobs. Failures go to an in-app
    // notice because alert() does nothing in the macOS webview.
    const run = async (failureLabel: string, operation: () => Promise<void>) => {
        setIsRunning(true);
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
        }
    };

    const find = () => {
        const { dir } = folder;
        if (!dir) return;
        setWaiting(null);
        return run('Finding duplicates failed', async () => {
            const result = await FindDuplicates(dir, 8);
            const skipped = result.notCompared;
            const note = skipped > 0 ? `${skipped} photo${skipped !== 1 ? 's' : ''} could not be compared.` : '';
            const groups = result.duplicateGroups ?? [];
            if (now.current.folder.dir !== dir) {
                if (groups.length > 0) setWaiting({ dir, plan: groups, note });
                return;
            }
            // Show photos by date taken. Files that were not compared, such as videos, go last.
            const order = new Map((result.uniquePhotos || []).map((p, i) => [p.Path, i]));
            const rank = (p: model.Photo) => order.get(p.Path) ?? order.size;
            folder.update(list => [...list].sort((a, b) => rank(a) - rank(b)));

            setNotComparedNote(note);
            if (groups.length > 0) {
                setPlan(groups);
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
        const { dir } = folder;
        return run('Moving duplicates failed', async () => {
            const result = await MoveDuplicates(dir, paths);
            const newPaths = new Map(result.moved.map(m => [m.originalPath, m.movedPath]));
            const movedPhotos = planned
                .filter(p => newPaths.has(p.Path))
                .map(p => model.Photo.createFrom({ ...p, Path: newPaths.get(p.Path) }));

            // In another folder by now, there is nothing on screen to change. The
            // folder shows the result when it is opened again.
            const open = now.current.folder.dir === dir;
            if (open && result.moved.length > 0) setUndoCount(result.moved.length);
            if (open && movedPhotos.length > 0) {
                const { folder, active } = now.current;
                const next = successor(folder.photos, active.path, newPaths);
                folder.update(list => list.filter(p => !newPaths.has(p.Path)));
                setGroups(prev => [...prev, movedPhotos]);
                setCompleted(true);
                if (newPaths.has(active.path)) active.show(next);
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
            // Not awaited: the reload also builds thumbnails, which undo need not wait for.
            if (now.current.folder.dir === dir) void reload(dir);

            const parts = [`Restored ${result.restored} file${result.restored !== 1 ? 's' : ''}.`];
            if (result.renamed.length > 0) parts.push(`${result.renamed.length} got a new name because the original name was taken.`);
            if (result.missing.length > 0) parts.push(`${result.missing.length} were no longer in the duplicates folder.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be restored: ${result.errors[0]}`);
            setNotice(parts.join(' '));
        });
    };

    return {
        groups, completed, undoCount, plan, notComparedNote, notice, isRunning,
        waiting: waiting && { dir: waiting.dir, groups: waiting.plan.length },
        dismissNotice: () => setNotice(null),
        restore, find, confirmMove, cancelPlan: () => setPlan(null), undo,
    };
}
