import { useLayoutEffect, useRef, useState } from 'react';
import {
    CheckDedupStatus, FindDuplicates, GetSimilarGroups, MoveDuplicates, UndoDuplicateMove,
} from '../../wailsjs/go/app/App';
import { app, model } from '../../wailsjs/go/models';
import type { SimilarShots } from '../stacks';
import type { ActivePhoto } from './useActivePhoto';
import type { Folder, FolderLoad } from './useFolder';
import type { History } from '../history';

/** Finding, moving and restoring the duplicates of the open folder. */
export interface Duplicates {
    /** Photos that were moved aside, one list per move. */
    groups: model.Photo[][];
    /** The groups of similar shots of the open folder that are still together. */
    similar: SimilarShots[];
    completed: boolean;
    undoCount: number;
    /** The photos that a move or an undo is taking somewhere right now. */
    movingPaths: ReadonlySet<string>;
    /** What was found and waits for the user's confirmation. */
    plan: app.DuplicateGroup[] | null;
    notComparedNote: string;
    notice: string | null;
    /** The notice is about something that went wrong, so it should not leave by itself. */
    noticeIsProblem: boolean;
    /** The notice is about a move, which can be put back. */
    noticeCanUndo: boolean;
    isRunning: boolean;
    /** The result of a search of a folder that is no longer open. It shows when the folder is opened. */
    waiting: { dir: string; groups: number } | null;
    dismissNotice: () => void;
    /** Loads what an earlier visit to the folder left behind. */
    restore: (load: FolderLoad) => Promise<void>;
    find: () => Promise<void> | undefined;
    confirmMove: (reload: (dir: string) => Promise<void>) => Promise<void> | undefined;
    cancelPlan: () => void;
    /** Puts the last moved files back, then reads the folder again. */
    undo: (reload: (dir: string) => Promise<void>) => Promise<void> | undefined;
}

// The photo that becomes current when the current one is moved away: the next one
// that stays, or the one before it.
function successor(photos: model.Photo[], path: string, gone: { has: (path: string) => boolean }): model.Photo | null {
    const at = photos.findIndex(p => p.Path === path);
    const stays = (p: model.Photo) => !gone.has(p.Path);
    return photos.slice(at + 1).find(stays) ?? photos.slice(0, Math.max(at, 0)).reverse().find(stays) ?? null;
}

const NOTHING: ReadonlySet<string> = new Set();
const NO_GROUPS: SimilarShots[] = [];

/** Holds the state of the duplicate operations. */
export function useDuplicates(folder: Folder, active: ActivePhoto, history: History): Duplicates {
    const [groups, setGroups] = useState<model.Photo[][]>([]);
    // Kept with their folder, as a search or a move can end after another one is open.
    const [stored, setStored] = useState({ dir: '', groups: NO_GROUPS });
    const [completed, setCompleted] = useState(false);
    const [undoCount, setUndoCount] = useState(0);
    // What a search found, kept with its folder and offered only while that one is open.
    const [found, setFound] = useState<{ dir: string; groups: app.DuplicateGroup[]; note: string } | null>(null);
    const [movingPaths, setMovingPaths] = useState(NOTHING);
    const [notice, setNotice] = useState<string | null>(null);
    const [noticeIsProblem, setNoticeIsProblem] = useState(false);
    // The folder of the move the notice is about, while it can be put back. Undo
    // puts back the latest batch of the open folder, so it is offered there only.
    const [undoableDir, setUndoableDir] = useState<string | null>(null);
    const [isRunning, setIsRunning] = useState(false);
    // Work ends long after it started, when another folder may be open and the
    // person has moved on, so it asks for what is current then.
    const now = useRef({ folder, active });
    useLayoutEffect(() => {
        now.current = { folder, active };
    });
    // Counts how often a folder has been read.
    const restores = useRef(0);
    const here = found && found.dir === folder.dir ? found : null;
    const plan = here?.groups ?? null;

    // Only the newest read counts: one of a slow drive can end after a later one.
    const reads = useRef(0);
    const readSimilar = async (dir: string) => {
        const mine = ++reads.current;
        try {
            const groups = (await GetSimilarGroups(dir)) ?? [];
            if (mine !== reads.current) return;
            setStored({
                dir,
                groups: groups.map(g => ({
                    shots: g.shots.map(s => ({ paths: s.files.map(f => f.Path), keep: s.keep })),
                })),
            });
        } catch (e) {
            // The photos are then shown one by one, as before a search.
            console.warn('[duplicates] could not read the similar shots:', e);
        }
    };

    const restore = async (load: FolderLoad) => {
        restores.current++;
        setGroups([]);
        setCompleted(false);
        setUndoCount(0);
        // Not waited for: reading them looks at every file of the groups.
        void readSimilar(load.dir);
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
        setNoticeIsProblem(false);
        setUndoableDir(null);
        try {
            await operation();
        } catch (e) {
            console.error(`[duplicates] ${failureLabel}:`, e);
            if (!String(e).includes('context canceled')) {
                setNoticeIsProblem(true);
                setNotice(`${failureLabel}: ${e}`);
            }
        } finally {
            setIsRunning(false);
        }
    };

    const find = () => {
        const { dir } = folder;
        if (!dir) return;
        setFound(null);
        return run('Finding duplicates failed', async () => {
            const result = await FindDuplicates(dir, 8);
            const skipped = result.notCompared;
            const note = skipped > 0 ? `${skipped} photo${skipped !== 1 ? 's' : ''} could not be compared.` : '';
            const groups = result.duplicateGroups ?? [];
            if (groups.length > 0) setFound({ dir, groups, note });
            if (now.current.folder.dir !== dir) return;
            void readSimilar(dir);
            // Show photos by date taken. Files that were not compared, such as videos, go last.
            const order = new Map((result.uniquePhotos || []).map((p, i) => [p.Path, i]));
            const rank = (p: model.Photo) => order.get(p.Path) ?? order.size;
            folder.update(list => [...list].sort((a, b) => rank(a) - rank(b)));
            if (groups.length === 0) setNotice(`No duplicates found. No files were moved. ${note}`.trim());
        });
    };

    // Shows none of these photos until the operation has ended.
    const whileMoving = async (paths: Set<string>, operation: () => Promise<void>) => {
        setMovingPaths(paths);
        try {
            await operation();
        } finally {
            setMovingPaths(NOTHING);
        }
    };

    const confirmMove = (reload: (dir: string) => Promise<void>) => {
        if (!plan) return;
        const shots = plan.flatMap(g => g.duplicates);
        const planned = shots.flatMap(shot => shot.files);
        // Everything the dialog listed, including the edit files that go with a photo.
        const paths = shots.flatMap(shot => [...shot.files.map(f => f.Path), ...shot.sidecars]);
        setFound(null);
        const { dir } = folder;
        const leaving = new Set(planned.map(p => p.Path));
        if (leaving.has(active.path)) active.show(successor(folder.photos, active.path, leaving));
        const before = restores.current;
        return run('Moving duplicates failed', () => whileMoving(leaving, async () => {
            const result = await MoveDuplicates(dir, paths);
            const newPaths = new Map(result.moved.map(m => [m.originalPath, m.movedPath]));
            const movedPhotos = planned
                .filter(p => newPaths.has(p.Path))
                .map(p => model.Photo.createFrom({ ...p, Path: newPaths.get(p.Path) }));

            // In another folder by now, there is nothing on screen to change. The
            // folder shows the result when it is opened again.
            const open = now.current.folder.dir === dir;
            // Read again since the move started, the list may hold files from before
            // and after it, so it is read once more.
            if (open && restores.current !== before) {
                await reload(dir);
            } else if (open) {
                if (result.moved.length > 0) setUndoCount(result.moved.length);
                if (movedPhotos.length > 0) {
                    now.current.folder.update(list => list.filter(p => !newPaths.has(p.Path)));
                    setGroups(prev => [...prev, movedPhotos]);
                    setCompleted(true);
                }
            }

            // Asked again: the folder may have changed while it was read once more.
            if (now.current.folder.dir === dir) void readSimilar(dir);

            // A rating file written since the search goes along unasked.
            const parts = [`Moved ${result.moved.length} of ${Math.max(paths.length, result.moved.length)} files.`];
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be moved: ${result.errors[0]}`);
            if (result.moved.length > 0) {
                const n = result.moved.length;
                history.recordMove(dir, 'similar', `Move ${n} similar ${n === 1 ? 'file' : 'files'}`);
                setUndoableDir(dir);
            }
            setNoticeIsProblem(result.errors.length > 0);
            setNotice(parts.join(' '));
        }));
    };

    const undo = (reload: (dir: string) => Promise<void>) => {
        const { dir } = folder;
        if (!dir) return;
        // As for rejects: whichever way it is asked, the step goes.
        history.dropMove(dir, 'similar');
        const returning = new Set(groups.flat().map(p => p.Path));
        return run('Undo failed', () => whileMoving(returning, async () => {
            const result = await UndoDuplicateMove(dir);
            // Waited for, so that the photos stay out of reach until the new list is there.
            // Reading the folder again reads the groups, too.
            if (now.current.folder.dir === dir) await reload(dir);

            const parts = [`Restored ${result.restored} file${result.restored !== 1 ? 's' : ''}.`];
            if (result.renamed.length > 0) parts.push(`${result.renamed.length} got a new name because the original name was taken.`);
            if (result.missing.length > 0) parts.push(`${result.missing.length} were no longer in the duplicates folder.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be restored: ${result.errors[0]}`);
            setNoticeIsProblem(result.errors.length > 0 || result.missing.length > 0);
            setNotice(parts.join(' '));
        }));
    };

    return {
        groups, completed, undoCount, plan, notice, noticeIsProblem, isRunning, movingPaths,
        similar: stored.dir === folder.dir ? stored.groups : NO_GROUPS,
        noticeCanUndo: undoableDir === folder.dir,
        notComparedNote: here?.note ?? '',
        waiting: found && !here ? { dir: found.dir, groups: found.groups.length } : null,
        dismissNotice: () => setNotice(null),
        restore, find, confirmMove, cancelPlan: () => setFound(null), undo,
    };
}
