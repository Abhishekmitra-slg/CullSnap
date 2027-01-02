import { useCallback, useRef, useState } from 'react';
import {
    GetExportedStatus, GetRatingsForDirectory, GetRejected, GetSelections, SetMarks, SetPhotoFlags, SetPhotoRatings,
} from '../../wailsjs/go/app/App';
import type {MarkChange} from '../backend';
import { History, type Flag, type Step } from '../history';
import { baseName } from '../paths';
import {stepOf} from '../review/rows';
import type { FolderLoad } from './useFolder';

export type { Flag } from '../history';

export interface Marks {
    picked: Set<string>;
    rejected: Set<string>;
    exported: Set<string>;
    ratings: Record<string, number>;
    restore: (load: FolderLoad) => Promise<void>;
    /** The folder whose saved marks are there, '' before the first. */
    loadedDir: string;
    /** Gives all the photos one flag, with one call to the backend. */
    setFlag: (paths: string[], flag: Flag) => Promise<void>;
    /** Picks all the photos, or takes the picks away if all are picked. */
    togglePick: (paths: string[]) => Promise<void>;
    setRating: (paths: string[], stars: number) => Promise<void>;
    /** Sets a star rating, or clears it if all the photos already have that one. */
    rate: (paths: string[], stars: number) => Promise<void>;
    /** Loads the ratings again, after the backend took some from .xmp files. */
    reloadRatings: (dir: string) => Promise<void>;
    /** Exporting marks a photo and leaves its pick. */
    markExported: (paths: string[]) => void;
    history: History;
    /** Makes all marks set by act one step of the history. act must not wait. */
    asOneStep: (act: () => void) => Step | null;
    /** What a file carries now, readable before React has drawn. */
    flagOf: (path: string) => Flag;
    starsOf: (path: string) => number;
    /** Waits for the saves of these files that are still running. */
    settled: (paths: string[]) => Promise<void>;
    /** Waits for every save that is still running. */
    allSaved: () => Promise<void>;
    /**
     * Applies the changes of an undo or redo, which are not steps themselves.
     * Returns the files the backend left out because they had changed, or null
     * if nothing was saved.
     */
    change: (changes: MarkChange[]) => Promise<string[] | null>;
    /**
     * Takes in marks that the backend wrote without a key press: shows them and
     * records what changed, so that undo takes them back. by and run are given
     * for marks an assistant set itself.
     */
    takeIn: (changes: MarkChange[], by?: string, run?: number) => Promise<void>;
    /** Says which change could not be saved and was taken back. */
    problem: string | null;
    dismissProblem: () => void;
}

/** The saves of one value of one photo, numbered in the order they were asked for. */
interface Saves {
    latest: number;
    pending: number;
    /** The newest save that succeeded, and the newest that failed. */
    saved: number;
    failed: number;
    reason: unknown;
    /** The steps of the history that hold a save that failed and is not yet reported. */
    steps: Step[];
}

function startSave(all: Map<string, Saves>, path: string): [Saves, number] {
    let saves = all.get(path);
    if (!saves) {
        saves = { latest: 0, pending: 0, saved: 0, failed: 0, reason: null, steps: [] };
        all.set(path, saves);
    }
    saves.pending++;
    return [saves, ++saves.latest];
}

function withPaths(set: Set<string>, paths: string[], present: (path: string) => boolean): Set<string> {
    const next = new Set(set);
    for (const path of paths) {
        if (present(path)) next.add(path);
        else next.delete(path);
    }
    return next;
}

function withRatings(ratings: Record<string, number>, paths: string[], stars: (path: string) => number) {
    const next = { ...ratings };
    for (const path of paths) next[path] = stars(path);
    return next;
}

/**
 * Holds the picks, rejects, exports and ratings, and saves changes to them. A
 * change shows at once, however many photos it is for. Once all saves of a photo
 * have ended and the newest one failed, that photo goes back to what was saved last. Saves are told apart by number, because
 * a later change may ask for the same value as an earlier one.
 * dir is the folder of the shown photos.
 */
export function useMarks(dir: string): Marks {
    const [picked, setPicked] = useState<Set<string>>(new Set());
    const [rejected, setRejected] = useState<Set<string>>(new Set());
    const [exported, setExported] = useState<Set<string>>(new Set());
    const [ratings, setRatings] = useState<Record<string, number>>({});
    const [loadedDir, setLoadedDir] = useState('');
    const [problem, setProblem] = useState<string | null>(null);
    // What is shown, readable at once: two keys can arrive before React has drawn.
    const pickedRef = useRef(picked);
    const rejectedRef = useRef(rejected);
    const ratingsRef = useRef(ratings);
    // What the database has, as far as known.
    const savedPickedRef = useRef(new Set<string>());
    const savedRejectedRef = useRef(new Set<string>());
    const savedRatingsRef = useRef<Record<string, number>>({});
    const flagSavesRef = useRef(new Map<string, Saves>());
    const ratingSavesRef = useRef(new Map<string, Saves>());
    const [history] = useState(() => new History());
    // The folder whose saved marks are on screen.
    const readyRef = useRef('');
    // The saves that have not ended, of flags and ratings.
    const writesRef = useRef(new Map<Promise<unknown>, string[]>());
    // How many flag changes were ever asked for.
    const flagChangesRef = useRef(0);
    // Counts loads of saved marks: after one, the screen already shows the database.
    const restoreSeqRef = useRef(0);
    // The rating saves that have not ended, and how many were ever asked for.
    const ratingWritesRef = useRef(new Set<Promise<void>>());
    const ratingChangesRef = useRef(0);

    const showPicked = useCallback((next: Set<string>) => {
        pickedRef.current = next;
        setPicked(next);
    }, []);
    const showRejected = useCallback((next: Set<string>) => {
        rejectedRef.current = next;
        setRejected(next);
    }, []);
    const showRatings = useCallback((next: Record<string, number>) => {
        ratingsRef.current = next;
        setRatings(next);
    }, []);

    const restore = async (load: FolderLoad) => {
        readyRef.current = '';
        history.enter(load.dir);
        const exportedStatus = await GetExportedStatus(load.dir);
        if (load.isStale()) return;
        setExported(new Set(Object.keys(exportedStatus || {})));

        let selections = new Set<string>();
        try {
            selections = new Set(Object.keys(await GetSelections(load.dir) || {}));
        } catch (e) {
            console.warn('[marks] failed to load selections:', e);
        }
        let rejects = new Set<string>();
        try {
            rejects = new Set(await GetRejected(load.dir) || []);
        } catch (e) {
            console.warn('[marks] failed to load rejects:', e);
        }
        if (load.isStale()) return;
        restoreSeqRef.current++;
        savedPickedRef.current = selections;
        showPicked(selections);
        savedRejectedRef.current = rejects;
        showRejected(rejects);

        let saved: Record<string, number> = {};
        try {
            saved = await GetRatingsForDirectory(load.dir) || {};
        } catch (e) {
            console.warn('[marks] failed to load ratings:', e);
        }
        if (load.isStale()) return;
        savedRatingsRef.current = saved;
        showRatings(saved);
        setLoadedDir(load.dir);
        readyRef.current = load.dir;
        history.opened();
    };

    // Saves one change of one or more photos, and takes it back for those whose
    // newest save failed.
    const save = useCallback(async (
        all: Map<string, Saves>, paths: string[], what: string,
        write: () => Promise<void>, keep: (saved: string[]) => void, takeBack: (failed: string[]) => void,
        step: Step | null = null, part: 'flag' | 'stars' = 'flag',
    ) => {
        const started = paths.map(path => [path, ...startSave(all, path)] as const);
        const restored = restoreSeqRef.current;
        let reason: unknown;
        let ok = true;
        try {
            await write();
        } catch (e) {
            console.error(`[marks] failed to save ${what}:`, e);
            ok = false;
            reason = e;
        }
        const newer: string[] = [];
        const lost: [string, unknown][] = [];
        for (const [path, saves, seq] of started) {
            if (ok && seq > saves.saved) {
                saves.saved = seq;
                newer.push(path);
            } else if (!ok && seq > saves.failed) {
                saves.failed = seq;
                saves.reason = reason;
            }
            if (!ok && step) saves.steps.push(step);
            if (--saves.pending > 0) continue;
            const steps = saves.steps;
            saves.steps = [];
            if (saves.failed <= saves.saved) continue;
            // None of the failed saves reached the database, so none of their
            // steps has anything to take back.
            for (const failedStep of steps) history.forget(failedStep, [path], part);
            saves.saved = saves.failed; // reported, so it counts as settled
            lost.push([path, saves.reason]);
        }
        if (newer.length > 0) keep(newer);
        if (lost.length === 0) return;
        const name = lost.length === 1 ? baseName(lost[0][0]) : `${lost.length} photos`;
        setProblem(`Could not save the ${what} of ${name}: ${lost[0][1]}`);
        if (restored === restoreSeqRef.current) takeBack(lost.map(([path]) => path));
    }, [history]);

    const track = useCallback((paths: string[], write: Promise<unknown>) => {
        writesRef.current.set(write, paths);
        void write.finally(() => writesRef.current.delete(write));
    }, []);

    const flagOf = useCallback((path: string): Flag =>
        pickedRef.current.has(path) ? 'pick' : rejectedRef.current.has(path) ? 'reject' : 'none', []);
    const starsOf = useCallback((path: string) => ratingsRef.current[path] || 0, []);

    const setFlag = useCallback((paths: string[], flag: Flag) => {
        if (paths.length === 0) return Promise.resolve();
        const step = readyRef.current !== dir ? null
            : history.record(paths.map(path => ({ path, flag: { from: flagOf(path), to: flag } })));
        flagChangesRef.current++;
        showPicked(withPaths(pickedRef.current, paths, () => flag === 'pick'));
        showRejected(withPaths(rejectedRef.current, paths, () => flag === 'reject'));
        const write = save(flagSavesRef.current, paths, 'selection',
            () => SetPhotoFlags(paths, dir, flag),
            (saved) => {
                savedPickedRef.current = withPaths(savedPickedRef.current, saved, () => flag === 'pick');
                savedRejectedRef.current = withPaths(savedRejectedRef.current, saved, () => flag === 'reject');
            },
            (failed) => {
                showPicked(withPaths(pickedRef.current, failed, path => savedPickedRef.current.has(path)));
                showRejected(withPaths(rejectedRef.current, failed, path => savedRejectedRef.current.has(path)));
            }, step, 'flag');
        track(paths, write);
        return write;
    }, [dir, save, showPicked, showRejected, history, flagOf, track]);

    const togglePick = (paths: string[]) =>
        setFlag(paths, paths.every(path => pickedRef.current.has(path)) ? 'none' : 'pick');

    const setRating = useCallback((paths: string[], stars: number) => {
        if (paths.length === 0) return Promise.resolve();
        const step = readyRef.current !== dir ? null
            : history.record(paths.map(path => ({ path, stars: { from: starsOf(path), to: stars } })));
        showRatings(withRatings(ratingsRef.current, paths, () => stars));
        ratingChangesRef.current++;
        const write = save(ratingSavesRef.current, paths, 'rating',
            () => SetPhotoRatings(paths, stars),
            (saved) => { savedRatingsRef.current = withRatings(savedRatingsRef.current, saved, () => stars); },
            (failed) => showRatings(withRatings(ratingsRef.current, failed, path => savedRatingsRef.current[path] || 0)),
            step, 'stars');
        ratingWritesRef.current.add(write);
        void write.finally(() => ratingWritesRef.current.delete(write));
        track(paths, write);
        return write;
    }, [dir, save, showRatings, history, starsOf, track]);

    // An answer that was read before a key press must not replace it, so this
    // waits for the saves and reads again if another was asked for meanwhile.
    const reloadRatings = useCallback(async (folder: string) => {
        const restored = restoreSeqRef.current;
        for (;;) {
            await Promise.all(ratingWritesRef.current);
            const changes = ratingChangesRef.current;
            let saved: Record<string, number>;
            try {
                saved = await GetRatingsForDirectory(folder) || {};
            } catch (e) {
                console.warn('[marks] failed to load ratings again:', e);
                return;
            }
            if (restored !== restoreSeqRef.current) return;
            if (changes !== ratingChangesRef.current) continue;
            savedRatingsRef.current = saved;
            showRatings(saved);
            return;
        }
    }, [showRatings]);

    // Like reloadRatings, for the flags: what was read before a key press must
    // not replace it.
    const reloadFlags = useCallback(async (folder: string) => {
        const restored = restoreSeqRef.current;
        for (;;) {
            await Promise.all(writesRef.current.keys());
            const changes = flagChangesRef.current;
            let selections: Set<string>;
            let rejects: Set<string>;
            try {
                selections = new Set(Object.keys(await GetSelections(folder) || {}));
                rejects = new Set(await GetRejected(folder) || []);
            } catch (e) {
                console.warn('[marks] failed to load flags again:', e);
                return;
            }
            if (restored !== restoreSeqRef.current) return;
            if (changes !== flagChangesRef.current) continue;
            savedPickedRef.current = selections;
            savedRejectedRef.current = rejects;
            showPicked(selections);
            showRejected(rejects);
            return;
        }
    }, [showPicked, showRejected]);

    const change = useCallback(async (changes: MarkChange[]) => {
        if (changes.length === 0) return [];
        const flags = changes.filter(c => c.setFlag);
        const stars = changes.filter(c => c.setStars);
        const flagPaths = flags.map(c => c.path);
        const starPaths = stars.map(c => c.path);
        const flagTo = new Map(flags.map(c => [c.path, c.flagTo]));
        const starsTo = new Map(stars.map(c => [c.path, c.starsTo]));
        flagChangesRef.current++;
        ratingChangesRef.current++;
        showPicked(withPaths(pickedRef.current, flagPaths, path => flagTo.get(path) === 'pick'));
        showRejected(withPaths(rejectedRef.current, flagPaths, path => flagTo.get(path) === 'reject'));
        showRatings(withRatings(ratingsRef.current, starPaths, path => starsTo.get(path) ?? 0));

        // One call writes both, and each kind of save counts it as its own.
        const write = SetMarks(dir, changes).then(left => new Set(left || []));
        const done = write.then(() => {});
        const saves: Promise<void>[] = [];
        if (flags.length > 0) {
            saves.push(save(flagSavesRef.current, flagPaths, 'selection', () => done,
                (saved) => {
                    void write.then(left => {
                        const kept = saved.filter(path => !left.has(path));
                        savedPickedRef.current = withPaths(savedPickedRef.current, kept, path => flagTo.get(path) === 'pick');
                        savedRejectedRef.current = withPaths(savedRejectedRef.current, kept, path => flagTo.get(path) === 'reject');
                    });
                },
                (failed) => {
                    showPicked(withPaths(pickedRef.current, failed, path => savedPickedRef.current.has(path)));
                    showRejected(withPaths(rejectedRef.current, failed, path => savedRejectedRef.current.has(path)));
                }));
        }
        if (stars.length > 0) {
            const rating = save(ratingSavesRef.current, starPaths, 'rating', () => done,
                (saved) => {
                    void write.then(left => {
                        savedRatingsRef.current = withRatings(savedRatingsRef.current,
                            saved.filter(path => !left.has(path)), path => starsTo.get(path) ?? 0);
                    });
                },
                (failed) => showRatings(withRatings(ratingsRef.current, failed, path => savedRatingsRef.current[path] || 0)));
            ratingWritesRef.current.add(rating);
            void rating.finally(() => ratingWritesRef.current.delete(rating));
            saves.push(rating);
        }
        track([...flagPaths, ...starPaths], Promise.all(saves));
        await Promise.all(saves);
        let left: Set<string>;
        try {
            left = await write;
        } catch {
            return null; // reported by the saves
        }
        if (left.size > 0) {
            await reloadFlags(dir);
            await reloadRatings(dir);
        }
        return [...left];
    }, [dir, save, showPicked, showRejected, showRatings, track, reloadFlags, reloadRatings]);

    const takeIn = useCallback(async (changes: MarkChange[], by?: string, run?: number) => {
        if (readyRef.current !== dir || changes.length === 0) return;
        // Recorded at once, so that a mark made while they load lands above them.
        history.record(stepOf(changes), by, run);
        await reloadFlags(dir);
        await reloadRatings(dir);
    }, [dir, history, reloadFlags, reloadRatings]);

    const settled = useCallback(async (paths: string[]) => {
        const wanted = new Set(paths);
        await Promise.all([...writesRef.current].filter(([, of]) => of.some(p => wanted.has(p))).map(([write]) => write));
    }, []);

    const allSaved = useCallback(async () => { await Promise.all(writesRef.current.keys()); }, []);

    const asOneStep = useCallback((act: () => void) => history.asOneStep(act), [history]);

    const rate = (paths: string[], stars: number) =>
        setRating(paths, paths.every(path => (ratingsRef.current[path] || 0) === stars) ? 0 : stars);

    const markExported = (paths: string[]) => setExported(prev => new Set([...prev, ...paths]));

    return {
        picked, rejected, exported, ratings, restore, loadedDir, setFlag, togglePick, setRating, rate, reloadRatings, markExported,
        history, asOneStep, flagOf, starsOf, settled, allSaved, change, takeIn,
        problem, dismissProblem: () => setProblem(null),
    };
}
