import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { GetRejectUndoCount, MoveRejects, PlanRejects, UndoRejectMove } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { reportError } from '../errorLog';
import type { History } from '../history';
import { toast } from '../ui/Toast/toast';

const NOTHING: ReadonlySet<string> = new Set();

/** The folder on screen and what a move does to its list. */
export interface RejectsFolder {
    /** The open folder. */
    dir: string;
    /** Takes photos that were moved out of the list. */
    remove: (paths: ReadonlySet<string>) => void;
    /** Reads a folder again. */
    reload: (dir: string) => Promise<void>;
}

const files = (n: number) => `${n.toLocaleString('en-US')} ${n === 1 ? 'file' : 'files'}`;

/**
 * Moves the rejected photos of the open folder into their own folder and back. The
 * backend moves only what its last plan lists, so the plan that is on screen is
 * the one that is confirmed. leave is the rejected files that stay because the
 * photo they are part of is not shown as rejected.
 */
export function useRejects(folder: RejectsFolder, leave: string[], history: History) {
    const [asked, setAsked] = useState<{ dir: string; plan: app.RejectPlan; partners: boolean } | null>(null);
    const [planning, setPlanning] = useState(false);
    const [undoable, setUndoable] = useState({ dir: '', files: 0 });
    const [movingPaths, setMovingPaths] = useState(NOTHING);
    const [busy, setBusy] = useState(false);
    // Work ends after another folder may have been opened.
    const now = useRef({ folder, leave });
    useLayoutEffect(() => { now.current = { folder, leave }; });
    const planned = useRef(0);
    const waiting = useRef(false);
    const counted = useRef(0);
    // The toast of each folder's last move. Its Undo puts back whatever is latest,
    // so it must go once that is no longer the batch the toast speaks of.
    const offers = useRef(new Map<string, string>());
    const withdraw = (dir: string) => {
        const id = offers.current.get(dir);
        if (id === undefined) return;
        offers.current.delete(dir);
        toast.close(id);
    };

    // Asked from the backend, never worked out here: after one of two moves is
    // undone, or part of one, files are still in the rejects folder.
    const count = useCallback(async () => {
        const mine = ++counted.current;
        const { dir } = now.current.folder;
        if (!dir) return;
        try {
            const files = await GetRejectUndoCount(dir);
            if (mine === counted.current) setUndoable({ dir, files });
        } catch (e) {
            reportError('rejects', e);
        }
    }, []);

    // A question about another folder is not asked again on the way back.
    const [shownDir, setShownDir] = useState(folder.dir);
    if (shownDir !== folder.dir) {
        setShownDir(folder.dir);
        setAsked(null);
    }
    useEffect(() => {
        planned.current++;
        waiting.current = false;
        setPlanning(false);
        void count();
    }, [folder.dir, count]);

    const failed = (what: string, e: unknown) => {
        reportError('rejects', e);
        if (!String(e).includes('context canceled')) toast.show({ title: what, detail: String(e), kind: 'error' });
    };

    const plan = async (dir: string, partners: boolean) => {
        const mine = ++planned.current;
        waiting.current = true;
        setPlanning(true);
        try {
            // Never waits for an earlier plan: one for a drive that stopped answering does not end.
            const next = await PlanRejects(dir, partners, now.current.leave);
            if (mine !== planned.current || now.current.folder.dir !== dir) return;
            if (next.shots.length === 0) {
                setAsked(null);
                toast.show({ title: 'Nothing to move', detail: 'No rejected photo of this folder is on the disk.' });
                return;
            }
            setAsked({ dir, plan: next, partners });
        } catch (e) {
            if (mine !== planned.current) return;
            // What is on screen no longer matches its switch.
            setAsked(null);
            failed('Could not list the rejects', e);
        } finally {
            if (mine === planned.current) {
                waiting.current = false;
                setPlanning(false);
            }
        }
    };

    // Every way of putting a move back comes through here: the backend only ever
    // puts back the latest batch, so its step must not stay in the history.
    const undo = async (dir: string) => {
        history.dropMove(dir, 'rejects');
        withdraw(dir);
        setBusy(true);
        try {
            const result = await UndoRejectMove(dir);
            if (now.current.folder.dir === dir) await now.current.folder.reload(dir);
            const parts = [`Put back ${files(result.restored)}.`];
            if (result.renamed.length > 0) parts.push(`${result.renamed.length} got a new name because the original name was taken.`);
            if (result.missing.length > 0) parts.push(`${result.missing.length} were no longer in the rejects folder.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be put back: ${result.errors[0]}`);
            const problem = result.errors.length > 0 || result.missing.length > 0;
            toast.show({ title: 'Rejects', detail: parts.join(' '), kind: problem ? 'error' : 'info' });
        } catch (e) {
            failed('Could not put the rejects back', e);
        } finally {
            await count();
            setBusy(false);
        }
    };

    const confirm = async () => {
        if (!asked || waiting.current) return;
        planned.current++;
        const { dir, plan: { id, shots } } = asked;
        setAsked(null);
        setBusy(true);
        const leaving = new Set(shots.flatMap(shot => shot.files));
        setMovingPaths(leaving);
        try {
            const result = await MoveRejects(dir, id);
            const gone = new Set(result.moved.map(m => m.originalPath));
            if (now.current.folder.dir === dir) now.current.folder.remove(gone);
            const moved = shots.filter(shot => shot.files.some(file => gone.has(file))).length;
            if (moved > 0) history.recordMove(dir, 'rejects', `Move ${moved} ${moved === 1 ? 'reject' : 'rejects'}`);
            const parts = [`Moved ${files(result.moved.length)} to CullSnap Rejects.`];
            if (result.skipped.length > 0) parts.push(`${result.skipped.length} had changed and stayed.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be moved: ${result.errors[0]}`);
            withdraw(dir);
            const offer = toast.show({
                title: 'Rejects', detail: parts.join(' '), kind: result.errors.length > 0 ? 'error' : 'success',
                duration: result.errors.length > 0 ? 0 : 10_000,
                action: result.moved.length > 0 ? { label: 'Undo', onClick: () => void undo(dir) } : undefined,
            });
            if (result.moved.length > 0) offers.current.set(dir, offer);
        } catch (e) {
            failed('Could not move the rejects', e);
        } finally {
            setMovingPaths(NOTHING);
            await count();
            setBusy(false);
        }
    };

    return {
        /** What waits to be confirmed, while its folder is open. */
        asked: asked && asked.dir === folder.dir ? asked : null,
        /** How many files the last move can put back. */
        undoCount: undoable.dir === folder.dir ? undoable.files : 0,
        movingPaths,
        busy,
        ask: () => void plan(folder.dir, false),
        /** The plan of the latest choice is not here yet. */
        planning,
        setPartners: (partners: boolean) => {
            if (!asked) return;
            setAsked({ ...asked, partners });
            void plan(asked.dir, partners);
        },
        cancel: () => { planned.current++; waiting.current = false; setPlanning(false); setAsked(null); },
        confirm: () => void confirm(),
        undo: () => undo(folder.dir),
    };
}
