import { useCallback, useEffect, useLayoutEffect, useRef } from 'react';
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
    /** Puts the latest batch back. */
    undo: () => Promise<void>;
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
            const { marks: { history, settled }, options: { moves } } = latest.current;
            if (gone.current || moves.rejects.busy || moves.similar.busy) return;
            let step = history.next(way);
            if (!step) return;
            if (step.kind === 'marks') {
                await settled(step.changes.map(c => c.path));
                step = history.next(way); // a save that failed may have taken it
                if (!step) return;
            }
            const title = stepTitle(step, latest.current.options.count, baseName);
            const done = way === 'undo' ? 'Undid' : 'Redid';
            if (step.kind === 'move') {
                await putBack(step.of);
                toast.show({ title: `${done}: ${title}`, about: 'history' });
                return;
            }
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
        report(way, title, 0, options.count(elsewhere));
        return;
    }
    // The step for the other way goes on its list before the save, so that a mark
    // made meanwhile lands above it and takes redo away, as after any other step.
    const changing = new Set(changes.map(c => c.path));
    const next: Step = { kind: 'marks', changes: step.changes.filter(c => changing.has(c.path)).map(c => ({ ...c })) };
    marks.history.put(way === 'undo' ? 'redo' : 'undo', next);
    const recorded = marks.history.recorded;
    options.show([...changing]);

    const left = await marks.change(changes);
    if (left === null) {
        forget(marks, next, [...changing]);
        // Nothing was saved, so the step is still there to try again.
        if (way === 'undo' || recorded === marks.history.recorded) marks.history.put(way, step);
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
