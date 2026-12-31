import { useCallback, useEffect, useLayoutEffect, useRef, type RefObject } from 'react';
import { stepTitle, type MoveKind, type Step } from '../history';
import { baseName } from '../paths';
import { toast } from '../ui/Toast/toast';
import type { storage } from '../../wailsjs/go/models';
import type { Marks } from './useMarks';

type Way = 'undo' | 'redo';

/** One kind of move, as far as undo needs it. */
export interface Moves {
    /** While files of this kind are moving, nothing is undone. */
    busy: boolean;
    /** Puts the latest batch back, and says itself how that went. */
    undo: () => Promise<unknown>;
}

export interface HistoryOptions {
    /** How many shown photos these files are. */
    count: (paths: string[]) => number;
    /** Whether the file is still in the folder. */
    present: (path: string) => boolean;
    /** Brings the view to one of these files. */
    show: (paths: string[]) => void;
    moves: Record<MoveKind, Moves>;
}

/**
 * Undo and redo of marks and moves. Presses run one after the other, so that a
 * second one never overtakes the save of the first.
 */
export function useHistory(marks: Marks, options: HistoryOptions) {
    // Read when a press runs, which can be after several renders.
    const latest = useRef({ marks, options });
    useLayoutEffect(() => { latest.current = { marks, options }; });
    const queue = useRef(Promise.resolve());
    const gone = useRef(false);
    useEffect(() => {
        gone.current = false;
        return () => { gone.current = true; };
    }, []);

    // Every way of putting a batch back comes through here, the sidebar's and
    // the toast's too, so that the history never keeps a step for it.
    const putBack = useCallback(async (of: MoveKind) => {
        const { marks: { history }, options: { moves } } = latest.current;
        history.dropMove(of);
        await moves[of].undo();
    }, []);

    const run = useCallback((way: Way) => {
        queue.current = queue.current.then(async () => {
            const step = await settledStep(way, latest, gone);
            if (!step) return;
            if (step.kind === 'move') {
                await putBack(step.of);
                return;
            }
            const { marks: { history }, options: { count } } = latest.current;
            const title = stepTitle(step, count, baseName);
            history.take(way);
            await apply(latest.current, step, way, title);
        }).catch(e => console.error(`[history] failed to ${way}:`, e));
        return queue.current;
    }, [putBack]);

    return {
        undo: useCallback(() => run('undo'), [run]),
        redo: useCallback(() => run('redo'), [run]),
        undoMove: putBack,
    };
}

// The step a press means, once the saves it depends on have ended. A save that
// fails takes its step away, and a new mark or a move can arrive during the
// wait, so this looks again until the step waited for is still the newest.
async function settledStep(
    way: Way, latest: RefObject<{ marks: Marks; options: HistoryOptions }>, gone: RefObject<boolean>,
): Promise<Step | undefined> {
    const { history } = latest.current.marks;
    const folder = history.folder;
    for (let waited: Step | undefined; ;) {
        const { options: { moves } } = latest.current;
        if (gone.current || moves.rejects.busy || moves.similar.busy || folder !== history.folder) return undefined;
        const step = history.next(way);
        if (!step || step === waited || step.kind === 'move') return step;
        await latest.current.marks.settled(step.changes.map(c => c.path));
        waited = step;
    }
}

// Takes a step of marks back or does it again, and puts it on the other list.
async function apply(
    { marks, options }: { marks: Marks; options: HistoryOptions },
    step: Extract<Step, { kind: 'marks' }>, way: Way, title: string,
): Promise<void> {
    const changes: storage.MarkChange[] = [];
    const elsewhere: string[] = [];
    for (const { path, flag, stars } of step.changes) {
        if (!options.present(path)) continue;
        const [flagFrom, flagTo] = way === 'undo' ? [flag?.to, flag?.from] : [flag?.from, flag?.to];
        const [starsFrom, starsTo] = way === 'undo' ? [stars?.to, stars?.from] : [stars?.from, stars?.to];
        if (flag && marks.flagOf(path) !== flagFrom || stars && marks.starsOf(path) !== starsFrom) {
            elsewhere.push(path);
            continue;
        }
        changes.push({
            path,
            setFlag: !!flag, flagFrom: flagFrom ?? 'none', flagTo: flagTo ?? 'none',
            setStars: !!stars, starsFrom: starsFrom ?? 0, starsTo: starsTo ?? 0,
        });
    }
    if (changes.length === 0) {
        if (elsewhere.length > 0) report(way, title, 0, options.count(elsewhere));
        else toast.show({ title: `Could not ${way}: ${title}`, detail: 'Its files are no longer in this folder.', about: 'history' });
        return;
    }
    // The step for the other way goes on its list before the save, so that a mark
    // made meanwhile lands above it and takes redo away, as after any other step.
    const changing = new Set(changes.map(c => c.path));
    const next: Step = { kind: 'marks', changes: step.changes.filter(c => changing.has(c.path)).map(c => ({ ...c })) };
    marks.history.put(way === 'undo' ? 'redo' : 'undo', next);
    const { recorded, folder } = marks.history;
    options.show([...changing]);

    const left = await marks.change(changes);
    if (left === null) {
        forget(marks, next, [...changing]);
        // Nothing was saved, so the step is still there to try again: below what
        // was marked meanwhile, which for a redo means it is gone.
        const newer = marks.history.recorded - recorded;
        if (folder === marks.history.folder && (way === 'undo' || newer === 0)) marks.history.put(way, step, newer);
        return;
    }
    forget(marks, next, left);
    report(way, title,
        options.count([...changing].filter(path => !left.includes(path))), options.count([...elsewhere, ...left]));
}

function forget(marks: Marks, step: Step, paths: string[]): void {
    marks.history.forget(step, paths, 'flag');
    marks.history.forget(step, paths, 'stars');
}

// Says what was done, and what was left as it is.
function report(way: Way, title: string, applied: number, skipped: number): void {
    const done = way === 'undo' ? 'Undid' : 'Redid';
    if (skipped === 0) {
        if (applied > 0) toast.show({ title: `${done}: ${title}`, about: 'history' });
        return;
    }
    if (applied === 0) {
        toast.show({ title: `Could not ${way}: ${title}`, detail: 'It was changed elsewhere.', about: 'history' });
        return;
    }
    toast.show({
        title: `${done}: ${title}`, about: 'history',
        detail: `${applied} of ${applied + skipped}, ${skipped === 1 ? 'one was' : `${skipped} were`} changed elsewhere.`,
    });
}
