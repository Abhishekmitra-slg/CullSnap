export type Flag = 'pick' | 'reject' | 'none';

export interface FileChange {
    path: string;
    flag?: { from: Flag; to: Flag };
    stars?: { from: number; to: number };
}

/** The two ways of moving photos aside, each undone by the backend on its own. */
export type MoveKind = 'rejects' | 'similar';

/** One thing that Cmd+Z takes back. */
export type Step =
    // run is set for marks that an assistant set itself: those of one turn are
    // one step.
    | { kind: 'marks'; changes: FileChange[]; by?: string; run?: number }
    | { kind: 'move'; of: MoveKind; title: string };

/** How many steps are kept: more than anyone takes back by hand. */
const LIMIT = 200;

/**
 * The steps of one open folder. It holds files, not shown photos, because a RAW
 * and its JPEG may have carried different marks and each gets its own back. It
 * is not React state: a step is recorded on every mark key, and nothing on
 * screen depends on the list itself.
 */
export class History {
    private dir = '';
    private done: Step[] = [];
    private undone: Step[] = [];
    private open: FileChange[] | null = null;
    private openStep: Step | null = null;
    /** Counts the new steps, so that a failed one can go back below newer marks. */
    recorded = 0;
    /** Counts the folders, so that a step never lands in the history of another. */
    folder = 0;
    private ready = true;

    /**
     * Starts over for another folder. Reading the same one again keeps the
     * steps. Until opened is called nothing is recorded or taken back: the
     * marks on screen are not yet the saved ones.
     */
    enter(dir: string): void {
        this.ready = false;
        if (dir === this.dir) return;
        this.folder++;
        this.dir = dir;
        this.done = [];
        this.undone = [];
    }

    /** The saved marks of the folder are on screen. */
    opened(): void {
        this.ready = true;
    }

    /**
     * Adds what a mark changed, and returns the step that now holds it. by names
     * whoever suggested the marks that are applied, or, with run, whoever set
     * them in that run.
     */
    record(changes: FileChange[], by?: string, run?: number): Step | null {
        const real = changes.filter(c => c.flag && c.flag.from !== c.flag.to || c.stars && c.stars.from !== c.stars.to);
        if (!this.ready || real.length === 0) return null;
        const last = this.done.at(-1);
        if (run !== undefined && last?.kind === 'marks' && last.run === run) {
            for (const change of real) merge(last.changes, { ...change });
            this.undone = [];
            return last;
        }
        if (!this.open) return this.add({ kind: 'marks', changes: real, ...(by && { by }), ...(run !== undefined && { run }) });
        for (const change of real) merge(this.open, change);
        this.openStep ??= this.add({ kind: 'marks', changes: this.open });
        return this.openStep;
    }

    /**
     * Makes every mark recorded during act one step. act must not wait for
     * anything. Returns that step, or null if nothing was recorded (also when
     * called within another one).
     */
    asOneStep(act: () => void): Step | null {
        if (this.open) {
            act();
            return null;
        }
        this.open = [];
        try {
            act();
            return this.openStep;
        } finally {
            this.open = null;
            this.openStep = null;
        }
    }

    /** A move of another folder than the open one is not a step of this history. */
    recordMove(dir: string, of: MoveKind, title: string): void {
        if (dir !== this.dir) return;
        this.add({ kind: 'move', of, title });
    }

    /**
     * Forgets the newest move of a kind, however it was undone. The backend only
     * ever puts back the latest batch, so a step left behind would later put
     * back an older one that nobody asked for.
     */
    dropMove(dir: string, of: MoveKind): void {
        if (dir !== this.dir) return;
        for (let i = this.done.length - 1; i >= 0; i--) {
            const step = this.done[i];
            if (step.kind === 'move' && step.of === of) {
                this.done.splice(i, 1);
                break;
            }
        }
        this.undone = [];
    }

    /** Takes out what could not be saved; a step with nothing left goes. */
    forget(step: Step, paths: Iterable<string>, part: 'flag' | 'stars'): void {
        if (step.kind !== 'marks') return;
        const failed = new Set(paths);
        for (const change of step.changes) if (failed.has(change.path)) delete change[part];
        for (let i = step.changes.length - 1; i >= 0; i--) {
            if (!step.changes[i].flag && !step.changes[i].stars) step.changes.splice(i, 1);
        }
        if (step.changes.length > 0) return;
        this.done = this.done.filter(s => s !== step);
        this.undone = this.undone.filter(s => s !== step);
    }

    /** The newest step, still in the list. */
    next(way: 'undo' | 'redo'): Step | undefined {
        return this.ready ? (way === 'undo' ? this.done : this.undone).at(-1) : undefined;
    }

    take(way: 'undo' | 'redo'): Step | undefined {
        return (way === 'undo' ? this.done : this.undone).pop();
    }

    /**
     * Puts a step on the list that the given way takes from, below the newest
     * steps when some have been recorded since it was taken.
     */
    put(way: 'undo' | 'redo', step: Step, below = 0): void {
        const list = way === 'undo' ? this.done : this.undone;
        list.splice(Math.max(0, list.length - below), 0, step);
    }

    private add(step: Step): Step {
        this.recorded++;
        this.undone = [];
        this.done.push(step);
        if (this.done.length > LIMIT) this.done.shift();
        return step;
    }
}

// Joins a second change of a file within one step: it starts where the first did.
function merge(changes: FileChange[], next: FileChange): void {
    const earlier = changes.find(c => c.path === next.path);
    if (!earlier) {
        changes.push(next);
        return;
    }
    if (next.flag) earlier.flag = { from: earlier.flag?.from ?? next.flag.from, to: next.flag.to };
    if (next.stars) earlier.stars = { from: earlier.stars?.from ?? next.stars.from, to: next.stars.to };
}

/** What a step is called in a toast. count counts shown photos, not files. */
export function stepTitle(step: Step, count: (paths: string[]) => number, name: (path: string) => string): string {
    if (step.kind === 'move') return step.title;
    const paths = step.changes.map(c => c.path);
    const photos = count(paths);
    const what = photos === 1 ? name(paths[0]) : `${photos} photos`;
    if (step.by && step.run !== undefined) return `${photos} ${photos === 1 ? 'mark' : 'marks'} by ${step.by}`;
    if (step.by) return `${photos} ${photos === 1 ? 'mark' : 'marks'} suggested by ${step.by}`;
    const flags = step.changes.flatMap(c => c.flag ? [c.flag] : []);
    const stars = step.changes.flatMap(c => c.stars ? [c.stars] : []);
    if (flags.length > 0 && stars.length === 0) {
        if (flags.every(f => f.to === 'pick')) return `Pick ${what}`;
        if (flags.every(f => f.to === 'reject')) return `Reject ${what}`;
        if (flags.every(f => f.to === 'none' && f.from === 'pick')) return `Unpick ${what}`;
        if (flags.every(f => f.to === 'none' && f.from === 'reject')) return `Unreject ${what}`;
    }
    if (stars.length > 0 && flags.length === 0 && stars.every(s => s.to === stars[0].to)) {
        const to = stars[0].to;
        return to === 0 ? `Clear the stars of ${what}` : `${to} ${to === 1 ? 'star' : 'stars'} on ${what}`;
    }
    return `Mark ${what}`;
}
