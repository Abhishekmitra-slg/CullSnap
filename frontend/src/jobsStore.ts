// The backend's list of running and finished work, kept outside React state: its
// events arrive up to four times a second, and only what shows them may render.
import { useSyncExternalStore } from 'react';
import { GetJobs } from '../wailsjs/go/app/App';
import type {Job as BackendJob} from './backend';
import { EventsOn } from '../wailsjs/runtime/runtime';

/** How far back the time left looks, and how long it waits before it says anything. */
const WINDOW_MS = 20_000;
const SETTLE_MS = 5_000;

/** A job with what the window works out about it. */
export interface Job extends BackendJob {
    /** Seconds, or null while it can't be told. */
    timeLeft: number | null;
}

interface State {
    jobs: Job[];
    /** The ended jobs that the person has seen in Activity. An older job can end later. */
    seen: ReadonlySet<number>;
}

let state: State = { jobs: [], seen: new Set() };
const listeners = new Set<() => void>();
const samples = new Map<number, { at: number; done: number; step: string }[]>();
let stopListening: (() => void) | null = null;

function publish(next: State) {
    state = next;
    listeners.forEach(listener => listener());
}

// The speed of the last 20 seconds of the current step.
function timeLeft(job: BackendJob, now: number): number | null {
    if (job.state !== 'running' || job.total <= 0) {
        samples.delete(job.id);
        return null;
    }
    let of = samples.get(job.id) ?? [];
    if (of.length > 0 && of[0].step !== job.step) of = [];
    of.push({ at: now, done: job.done, step: job.step });
    while (of.length > 2 && now - of[1].at >= WINDOW_MS) of.shift();
    samples.set(job.id, of);

    const first = of[0];
    const elapsed = now - first.at;
    if (elapsed < SETTLE_MS || job.done <= first.done) return null;
    return (job.total - job.done) * elapsed / (job.done - first.done) / 1000;
}

function receive(list: BackendJob[] | null) {
    const now = Date.now();
    publish({ ...state, jobs: (list ?? []).map(job => ({ ...job, timeLeft: timeLeft(job, now) }) as Job) });
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    if (!stopListening) {
        let heard = false;
        stopListening = EventsOn('jobs-changed', (list: BackendJob[]) => {
            heard = true;
            receive(list);
        });
        // Events sent before anyone listened are gone, so the list is asked for once.
        Promise.resolve(GetJobs())
            .then(list => { if (!heard) receive(list); })
            .catch(e => console.error('[jobs] failed to list the running work:', e));
    }
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
            stopListening?.();
            stopListening = null;
        }
    };
}

/** The list of work, oldest first, and what of it the person has seen. */
export function useJobs(): State {
    return useSyncExternalStore(subscribe, () => state);
}

/**
 * The folder of the analysis that runs now, or ''. It only changes when a run
 * starts or ends, so what reads it does not render with every bit of progress.
 */
export function useRunningAnalysisDir(): string {
    return useSyncExternalStore(subscribe, () => state.jobs.find(job => job.kind === 'analysis' && job.ended === 0)?.dir ?? '');
}

/** Records that Activity has shown everything that is in the list now. */
export function markJobsSeen(): void {
    const unseen = state.jobs.filter(job => job.ended > 0 && !state.seen.has(job.id));
    if (unseen.length > 0) publish({ ...state, seen: new Set([...state.seen, ...unseen.map(job => job.id)]) });
}

/** Empties the store, between two tests. */
export function resetJobs(): void {
    stopListening?.();
    stopListening = null;
    listeners.clear();
    samples.clear();
    state = { jobs: [], seen: new Set() };
}
