import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { MoveRejects, PlanRejects, UndoRejectMove } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { reportError } from '../errorLog';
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
 * the one that is confirmed. markedDir is the folder whose marks have been read.
 */
export function useRejects(folder: RejectsFolder, markedDir: string, rejects: number) {
    const [asked, setAsked] = useState<{ dir: string; plan: app.RejectPlan; partners: boolean } | null>(null);
    const [undoable, setUndoable] = useState({ dir: '', files: 0 });
    const [movingPaths, setMovingPaths] = useState(NOTHING);
    const [busy, setBusy] = useState(false);
    // Work ends after another folder may have been opened.
    const now = useRef(folder);
    useLayoutEffect(() => { now.current = folder; });
    const planned = useRef(0);

    // What an earlier visit moved can still be put back. Only a folder with rejects
    // is asked, since planning reads the disk.
    const rejected = useRef(rejects);
    useLayoutEffect(() => { rejected.current = rejects; });
    useEffect(() => {
        if (!markedDir || rejected.current === 0) return;
        let overtaken = false;
        PlanRejects(markedDir, false)
            .then(plan => { if (!overtaken) setUndoable({ dir: markedDir, files: plan.undoCount }); })
            .catch((e: unknown) => reportError('rejects', e));
        return () => { overtaken = true; };
    }, [markedDir]);

    const failed = (what: string, e: unknown) => {
        reportError('rejects', e);
        if (!String(e).includes('context canceled')) toast.show({ title: what, detail: String(e), kind: 'error' });
    };

    const plan = async (dir: string, partners: boolean) => {
        const mine = ++planned.current;
        try {
            const next = await PlanRejects(dir, partners);
            if (mine !== planned.current || now.current.dir !== dir) return;
            if (next.shots.length === 0) {
                setAsked(null);
                toast.show({ title: 'Nothing to move', detail: 'No rejected photo of this folder is on the disk.' });
                return;
            }
            setAsked({ dir, plan: next, partners });
        } catch (e) {
            failed('Could not list the rejects', e);
        }
    };

    const undo = async (dir: string) => {
        setBusy(true);
        try {
            const result = await UndoRejectMove(dir);
            setUndoable({ dir, files: 0 });
            if (now.current.dir === dir) await now.current.reload(dir);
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
            setBusy(false);
        }
    };

    const confirm = async () => {
        if (!asked) return;
        const { dir, plan: { id, shots } } = asked;
        setAsked(null);
        setBusy(true);
        const leaving = new Set(shots.flatMap(shot => shot.files));
        setMovingPaths(leaving);
        try {
            const result = await MoveRejects(dir, id);
            const gone = new Set(result.moved.map(m => m.originalPath));
            if (now.current.dir === dir) now.current.remove(gone);
            if (result.moved.length > 0) setUndoable({ dir, files: result.moved.length });
            const parts = [`Moved ${files(result.moved.length)} to CullSnap Rejects.`];
            if (result.skipped.length > 0) parts.push(`${result.skipped.length} had changed and stayed.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be moved: ${result.errors[0]}`);
            toast.show({
                title: 'Rejects', detail: parts.join(' '), kind: result.errors.length > 0 ? 'error' : 'success',
                duration: result.errors.length > 0 ? 0 : 10_000,
                action: result.moved.length > 0 ? { label: 'Undo', onClick: () => void undo(dir) } : undefined,
            });
        } catch (e) {
            failed('Could not move the rejects', e);
        } finally {
            setMovingPaths(NOTHING);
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
        setPartners: (partners: boolean) => { if (asked) void plan(asked.dir, partners); },
        cancel: () => { planned.current++; setAsked(null); },
        confirm: () => void confirm(),
        undo: () => void undo(folder.dir),
    };
}
