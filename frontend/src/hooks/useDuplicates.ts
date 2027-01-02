import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
    CheckDedupStatus, FindDuplicates, GetSimilarGroups, MoveDuplicates, SetSimilarKeep, UndoDuplicateMove,
} from '../../wailsjs/go/app/App';
import type {DuplicateShot, Photo, SimilarGroup} from '../backend';
import { parentPath } from '../paths';
import type { SimilarShots } from '../stacks';
import type { ActivePhoto } from './useActivePhoto';
import type { Folder, FolderLoad } from './useFolder';
import type { History } from '../history';
import { useBackendEvent } from './useBackendEvent';

/** One group as the confirmation shows it: what stays and what goes. */
export interface MovePlan {
    stays: DuplicateShot[];
    move: DuplicateShot[];
}

export interface Duplicates {
    /** The groups of similar shots of the open folder that are still together. */
    similar: SimilarShots[];
    /** The same groups with all the backend says about their shots. */
    stored: SimilarGroup[];
    completed: boolean;
    undoCount: number;
    /** What is in the folder “duplicates” of the open folder, if anything is. */
    movedAside: { count: number; path: string } | null;
    /** The photos that a move is taking away right now. */
    movingPaths: ReadonlySet<string>;
    /** A search of the open folder found groups that nobody has looked at yet. */
    found: boolean;
    seen: () => void;
    /** Reads the stored groups again, after photos left the folder another way. */
    reread: () => void;
    /** What waits for the user's confirmation. */
    plan: MovePlan[] | null;
    ask: (plan: MovePlan[], askedBy?: string) => void;
    /** The assistant that asked for the move that waits to be confirmed. */
    askedBy?: string;
    notComparedNote: string;
    setKeep: (path: string, keep: boolean) => Promise<void>;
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
function successor(photos: Photo[], path: string, gone: { has: (path: string) => boolean }): Photo | null {
    const at = photos.findIndex(p => p.Path === path);
    const stays = (p: Photo) => !gone.has(p.Path);
    return photos.slice(at + 1).find(stays) ?? photos.slice(0, Math.max(at, 0)).reverse().find(stays) ?? null;
}

const NOTHING: ReadonlySet<string> = new Set();
const NO_STORED: SimilarGroup[] = [];

export function useDuplicates(folder: Folder, active: ActivePhoto, history: History): Duplicates {
    // Kept with their folder, as a search or a move can end after another one is open.
    const [stored, setStored] = useState({ dir: '', groups: NO_STORED });
    const [completed, setCompleted] = useState(false);
    const [undoCount, setUndoCount] = useState(0);
    const [movedAside, setMovedAside] = useState<Duplicates['movedAside']>(null);
    // What a search found, kept with its folder and offered only while that one is open.
    const [found, setFound] = useState<{ dir: string; groups: number; note: string; seen: boolean } | null>(null);
    const [asked, setAsked] = useState<{ dir: string; plan: MovePlan[]; askedBy?: string } | null>(null);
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
    const plan = asked && asked.dir === folder.dir ? asked.plan : null;
    const groupsHere = stored.dir === folder.dir ? stored.groups : NO_STORED;
    const similar = useMemo(() => groupsHere.map(g => ({
        shots: g.shots.map(s => ({ paths: s.files.map(f => f.Path), keep: s.keep })),
    })), [groupsHere]);

    // Only the newest read counts: one of a slow drive can end after a later one.
    const reads = useRef(0);
    const readSimilar = async (dir: string) => {
        const mine = ++reads.current;
        try {
            const groups = (await GetSimilarGroups(dir)) ?? [];
            if (mine !== reads.current) return;
            setStored({ dir, groups });
        } catch (e) {
            // The photos are then shown one by one, as before a search.
            console.warn('[duplicates] could not read the similar shots:', e);
        }
    };

    // A search that a tool started, which nothing else here waits for.
    useBackendEvent<{ dir: string }>('similar:found', ({ dir }) => {
        if (now.current.folder.dir !== dir) return;
        setCompleted(true);
        void readSimilar(dir);
    });

    const restore = async (load: FolderLoad) => {
        restores.current++;
        setCompleted(false);
        setUndoCount(0);
        setMovedAside(null);
        // Not waited for: reading them looks at every file of the groups.
        void readSimilar(load.dir);
        try {
            const status = await CheckDedupStatus(load.dir);
            if (load.isStale()) return;
            setUndoCount(status?.undoCount || 0);
            const first = status?.duplicates?.[0]?.Path;
            if (first) setMovedAside({ count: status.duplicateCount, path: parentPath(first) });
            if (status?.hasDuplicates) setCompleted(true);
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
        setAsked(null);
        return run('Finding duplicates failed', async () => {
            const result = await FindDuplicates(dir, 8);
            const skipped = result.notCompared;
            const note = skipped > 0 ? `${skipped} photo${skipped !== 1 ? 's' : ''} could not be compared.` : '';
            const groups = result.duplicateGroups ?? [];
            if (groups.length > 0) setFound({ dir, groups: groups.length, note, seen: false });
            if (now.current.folder.dir !== dir) return;
            void readSimilar(dir);
            // Show photos by date taken. Files that were not compared, such as videos, go last.
            const order = new Map((result.uniquePhotos || []).map((p, i) => [p.Path, i]));
            const rank = (p: Photo) => order.get(p.Path) ?? order.size;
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
        const shots = plan.flatMap(g => g.move);
        const planned = shots.flatMap(shot => shot.files);
        // Everything the dialog listed, including the edit files that go with a photo.
        const paths = shots.flatMap(shot => [...shot.files.map(f => f.Path), ...shot.sidecars]);
        setAsked(null);
        const { dir } = folder;
        const leaving = new Set(planned.map(p => p.Path));
        if (leaving.has(active.path)) active.show(successor(folder.photos, active.path, leaving));
        const before = restores.current;
        return run('Moving duplicates failed', () => whileMoving(leaving, async () => {
            const result = await MoveDuplicates(dir, paths);
            const newPaths = new Set(result.moved.map(m => m.originalPath));

            // In another folder by now, there is nothing on screen to change. The
            // folder shows the result when it is opened again.
            const open = now.current.folder.dir === dir;
            // Read again since the move started, the list may hold files from before
            // and after it, so it is read once more.
            if (open && restores.current !== before) {
                await reload(dir);
            } else if (open) {
                if (result.moved.length > 0) setUndoCount(result.moved.length);
                if (newPaths.size > 0) {
                    now.current.folder.update(list => list.filter(p => !newPaths.has(p.Path)));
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
        return run('Undo failed', async () => {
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
        });
    };

    const setKeep = async (path: string, keep: boolean) => {
        const { dir } = folder;
        try {
            await SetSimilarKeep(dir, path, keep);
        } catch (e) {
            console.error('[duplicates] could not save which photo stays:', e);
            setNoticeIsProblem(true);
            setNotice(`Could not save which photo stays: ${e}`);
        }
        await readSimilar(dir);
    };

    return {
        completed, undoCount, movedAside, plan, stored: groupsHere, similar, setKeep,
        found: !!here && !here.seen,
        // Kept after it was looked at: the confirmation still tells what was not compared.
        seen: () => setFound(found => found && found.dir === folder.dir ? { ...found, seen: true } : found),
        reread: () => void readSimilar(now.current.folder.dir),
        ask: (plan: MovePlan[], askedBy?: string) => setAsked({ dir: folder.dir, plan, askedBy }), askedBy: asked?.askedBy, notice, noticeIsProblem, isRunning, movingPaths,
        noticeCanUndo: undoableDir === folder.dir,
        notComparedNote: here?.note ?? '',
        waiting: found && !found.seen && !here ? { dir: found.dir, groups: found.groups } : null,
        dismissNotice: () => setNotice(null),
        restore, find, confirmMove, cancelPlan: () => setAsked(null), undo,
    };
}
