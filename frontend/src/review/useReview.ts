// The suggestions of the open folder and the review of one run of them. The
// backend keeps them; this reads them again whenever a run or a mark changes,
// as each row is compared with the photo as it is at that moment.
import {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {DismissProposal, GetOpenProposals, GetProposal, SetProposalChoices, UndoAssistantMarks} from '../../wailsjs/go/app/App';
import {EventsOn} from '../../wailsjs/runtime/runtime';
import type {MarkChange, Proposal} from '../backend';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import type {Step} from '../history';
import type {Marks} from '../hooks/useMarks';
import {filesOf} from '../shots';
import {toast} from '../ui/Toast/toast';
import {changesOf, rowsOf, stateOf, stepOf, STORED, suggested, summaryOf, type Row, type RowState} from './rows';

// The backend names a folder without a separator at its end, which the window's
// own name of it can have.
const sameFolder = (a: string, b: string) => trimmed(a) === trimmed(b);
const trimmed = (folder: string) => folder.replace(/(?<=[^\\/:])[\\/]+$/, '');

/** What arrives together is read once. */
const SOON_MS = 100;
/** Marks are saved before the rows are compared with them again. */
const REREAD_MS = 300;

interface Options {
    /** The open folder, '' for none. */
    dir: string;
    marks: Marks;
    raws: ReadonlyMap<string, string>;
    /** Shows these files and nothing else, and reports whether any is there. */
    showPhotos: (paths: string[]) => boolean;
    /** The files of the photos that are on screen now. */
    visible: ReadonlySet<string>;
    /** The files that the filter shows now. */
    filterRun: readonly string[];
    clearRunFilter: () => void;
    undo: () => void;
}

interface Applied {
    step: Step | null;
    paths: string[];
}

const NONE: ReadonlyMap<number, Proposal> = new Map();

export function useReview({dir, marks, raws, showPhotos, visible, filterRun, clearRunFilter, undo}: Options) {
    const [loaded, setLoaded] = useState<{dir: string; proposals: ReadonlyMap<number, Proposal>}>({dir: '', proposals: NONE});
    const [asked, setAsked] = useState<{run: number; paths: string[]; by: string} | null>(null);
    // "Later" on the bar of what waits: until more arrives or the folder changes.
    const [putOff, setPutOff] = useState(false);
    const applied = useRef(new Map<number, Applied>());
    // What an assistant marked itself, by run, to show it and to say how much of
    // it a take back left.
    const marked = useRef(new Map<number, {folder: string; paths: string[]}>());
    const dirRef = useRef(dir);
    dirRef.current = dir;

    const proposals = loaded.dir === dir ? loaded.proposals : NONE;
    const proposalsRef = useRef(proposals);
    proposalsRef.current = proposals;

    const keep = useCallback((folder: string, run: number, proposal: Proposal | null) => {
        if (folder !== dirRef.current) return;
        setLoaded(last => {
            const next = new Map(last.dir === folder ? last.proposals : NONE);
            // A run of another folder is not shown here: a program can suggest
            // about any folder that was opened.
            if (proposal && sameFolder(proposal.folder, folder)) next.set(run, proposal);
            else next.delete(run);
            return {dir: folder, proposals: next};
        });
    }, []);

    // A run that is gone is refused: it is dropped.
    const read = useCallback(async (folder: string, run: number): Promise<Proposal | null> => {
        try {
            const proposal = await GetProposal(run);
            keep(folder, run, proposal);
            return proposal;
        } catch (e) {
            reportError('review: read suggestions', e);
            keep(folder, run, null);
            return null;
        }
    }, [keep]);

    // A program decides how often it tells, and each read looks at every file of
    // a run: so one read of a run is under way and one waits, no more.
    const queued = useRef(new Map<string, 'waiting' | 'reading' | 'again'>());
    const schedule = useCallback((folder: string, run: number) => {
        const key = `${run}\n${folder}`;
        const state = queued.current.get(key);
        if (state === 'reading') queued.current.set(key, 'again');
        if (state) return;
        queued.current.set(key, 'waiting');
        setTimeout(() => {
            queued.current.set(key, 'reading');
            void read(folder, run).finally(() => {
                const again = queued.current.get(key) === 'again';
                queued.current.delete(key);
                if (again && folder === dirRef.current) schedule(folder, run);
            });
        }, SOON_MS);
    }, [read]);

    useEffect(() => {
        setPutOff(false);
        if (!dir) return;
        Promise.resolve(GetOpenProposals(dir))
            .then(waiting => Promise.all((waiting ?? []).map(p => read(dir, p.run))))
            .catch(e => reportError('review: list suggestions', e));
        // A conversation tells of its own runs, and the app of every other one.
        const changed = (p: {run: number; folder?: string}) => {
            if (p.folder !== undefined && !sameFolder(p.folder, dir)) return;
            setPutOff(false);
            schedule(dir, p.run);
        };
        const stops = [EventsOn('agent:proposal', changed), EventsOn('review:changed', changed)];
        return () => stops.forEach(stop => stop?.());
    }, [dir, read, schedule]);

    // What an assistant marked itself is already saved.
    const takeInRef = useRef(marks.takeIn);
    takeInRef.current = marks.takeIn;
    useEffect(() => {
        if (!dir) return;
        return EventsOn('agent:marked', (m: {run: number; by: string; folder: string; changes: MarkChange[]}) => {
            // The assistant's own taking back comes the same way, and leaves the list.
            const paths = new Set(marked.current.get(m.run)?.paths);
            for (const c of m.changes) {
                if ((c.setFlag && c.flagTo !== 'none') || (c.setStars && c.starsTo > 0)) {
                    paths.add(c.path);
                    continue;
                }
                // Taken back, maybe from an earlier turn than the one that says so.
                paths.delete(c.path);
                for (const own of marked.current.values()) own.paths = own.paths.filter(p => p !== c.path);
            }
            marked.current.set(m.run, {folder: m.folder, paths: [...paths]});
            // Another folder's marks are read when it is opened, and are no step
            // of this one's history.
            if (!sameFolder(m.folder, dirRef.current)) return;
            void takeInRef.current(m.changes, m.by, m.run);
        });
    }, [dir]);

    const takeBack = useCallback(async (run: number) => {
        try {
            const changes = await UndoAssistantMarks(run) ?? [];
            const own = marked.current.get(run);
            if (!own || sameFolder(own.folder, dirRef.current)) await takeInRef.current(changes);
            const left = (own?.paths.length ?? 0) - changes.length;
            marked.current.delete(run);
            toast.show(changes.length > 0
                ? {
                    title: `Took back ${changes.length === 1 ? '1 mark' : `${changes.length.toLocaleString('en-US')} marks`}`,
                    detail: left > 0 ? `${left.toLocaleString('en-US')} ${left === 1 ? 'was changed since and stays' : 'were changed since and stay'}.` : undefined,
                    about: 'history',
                }
                : {title: 'Nothing to take back', detail: 'The marks were changed since.', about: 'history'});
        } catch (e) {
            reportError('review: take back marks', e);
            toast.show({title: 'Not taken back', detail: messageOf(e), kind: 'error'});
        }
    }, []);

    // A mark changes how each row stands.
    const {picked, rejected, ratings} = marks;
    useEffect(() => {
        const timer = setTimeout(() => {
            for (const run of proposalsRef.current.keys()) void read(dirRef.current, run);
        }, REREAD_MS);
        return () => clearTimeout(timer);
    }, [picked, rejected, ratings, read]);

    const rows = useMemo(() => [...proposals.values()].sort((a, b) => b.run - a.run).flatMap(rowsOf), [proposals]);
    const byFile = useMemo(() => {
        const result = new Map<string, Row[]>();
        for (const row of rows) result.set(row.path, [...result.get(row.path) ?? [], row]);
        return result;
    }, [rows]);

    /** What waits, the newest first, also of conversations that are over. */
    const open = useMemo(() => [...proposals.values()].sort((a, b) => b.run - a.run).flatMap(p => summaryOf(p) ?? []), [proposals]);

    // The bar keeps to the run it shows until that one is decided, so that one
    // that arrives just before a click is not opened in its place.
    const [kept, setKept] = useState(0);
    const waiting = open.find(p => p.run === kept) ?? open[0];
    if ((waiting?.run ?? 0) !== kept) setKept(waiting?.run ?? 0);

    /** The rows of a shown photo: those of its files. */
    const rowsAt = useCallback((path: string): Row[] => filesOf([path], raws).flatMap(file => byFile.get(file) ?? []), [byFile, raws]);

    // The review lasts as long as its filter: a chip or "Clear filters" ends it too.
    const review = asked && asked.paths === filterRun ? asked : null;
    // Only what was there when the review began and can be seen is reviewed: a
    // row added meanwhile, or hidden in a closed stack, must not be applied unseen.
    const inReview = useMemo(() => {
        if (!review) return [];
        const began = new Set(review.paths);
        return rows.filter(r => r.run === review.run && began.has(r.path) && visible.has(r.path));
    }, [rows, review, visible]);
    const accepted = inReview.filter(r => stateOf(r) === 'accepted');

    const start = useCallback(async (run: number) => {
        const proposal = await read(dirRef.current, run);
        if (!proposal) return;
        const waiting = rowsOf(proposal);
        const paths = waiting.map(r => r.path);
        if (paths.length === 0 || !showPhotos(paths)) {
            toast.show({title: 'Nothing is left to review', kind: 'info'});
            return;
        }
        setAsked({run, paths, by: waiting[0].by});
    }, [read, showPhotos]);

    const done = useCallback(() => {
        setAsked(null);
        clearRunFilter();
    }, [clearRunFilter]);

    const choose = useCallback((paths: string[], state: RowState) => {
        if (!review) return;
        const files = new Set(filesOf(paths, raws));
        const chosen = inReview.filter(r => files.has(r.path)).map(r => r.path);
        if (chosen.length === 0) return;
        const proposal = proposalsRef.current.get(review.run);
        if (proposal) {
            const wanted = new Set(chosen);
            keep(dirRef.current, review.run, {
                ...proposal, rows: proposal.rows.map(r => (wanted.has(r.path) ? {...r, choice: STORED[state]} : r)),
            } as Proposal);
        }
        SetProposalChoices(review.run, chosen, STORED[state]).catch(e => {
            reportError('review: keep a choice', e);
            void read(dirRef.current, review.run);
        });
    }, [review, inReview, raws, keep, read]);

    /** Applies what is accepted in the review, or, from the card, every row that fits. */
    const apply = useCallback(async (run: number, only: 'accepted' | 'fits') => {
        const folder = dirRef.current;
        // In a review, what is applied is what the person saw.
        const seen = only === 'accepted' ? new Map(inReview.map(r => [r.path, suggested(r)])) : null;
        await marks.allSaved();
        const proposal = await read(folder, run);
        if (!proposal || folder !== dirRef.current) return;
        const chosen = rowsOf(proposal).filter(r => (seen
            ? seen.get(r.path) === suggested(r) && stateOf(r) === 'accepted' : r.status === 'fits' && stateOf(r) !== 'left'));
        if (chosen.length === 0) {
            toast.show({title: 'Nothing to apply', kind: 'info'});
            return;
        }
        const changes = changesOf(chosen);
        const paths = changes.map(c => c.path);
        const step = marks.history.record(stepOf(changes), chosen[0].by);
        const forget = (lost: string[]) => {
            if (!step) return;
            marks.history.forget(step, lost, 'flag');
            marks.history.forget(step, lost, 'stars');
        };
        done();
        const left = await marks.change(changes);
        if (left === null) {
            forget(paths);
            return; // useMarks says what could not be saved
        }
        forget(left);
        const kept = paths.filter(path => !left.includes(path));
        applied.current.set(run, {step, paths: kept});
        void read(folder, run);
        toast.show({
            title: `Applied ${kept.length.toLocaleString('en-US')}`,
            detail: left.length > 0 ? `${left.length.toLocaleString('en-US')} changed meanwhile and ${left.length === 1 ? 'was' : 'were'} left as ${left.length === 1 ? 'it is' : 'they are'}.` : undefined,
            kind: 'success', about: 'history',
            action: step && kept.length > 0 ? {label: 'Undo', onClick: () => undoRun(run)} : undefined,
        });
        // undoRun reads only refs and stable functions.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [marks, read, done, inReview]);

    const undoRef = useRef(undo);
    undoRef.current = undo;
    const historyRef = useRef(marks.history);
    historyRef.current = marks.history;

    // Undo takes back the newest step, so it is this one only until another mark.
    const undoRun = useCallback((run: number) => {
        const step = applied.current.get(run)?.step;
        if (step && historyRef.current.next('undo') === step) {
            undoRef.current();
            return;
        }
        toast.show({title: 'Not undone', detail: 'You marked photos after that. Cmd/Ctrl+Z takes back one step at a time.', about: 'history'});
    }, []);

    const showApplied = useCallback((run: number) => {
        const paths = [...new Set([...applied.current.get(run)?.paths ?? [], ...marked.current.get(run)?.paths ?? []])];
        if (paths.length > 0) showPhotos(paths);
    }, [showPhotos]);

    const dismiss = useCallback(async (run: number) => {
        const folder = dirRef.current;
        try {
            await DismissProposal(run);
        } catch (e) {
            reportError('review: dismiss', e);
            toast.show({title: 'Not dismissed', detail: messageOf(e), kind: 'error'});
            return;
        }
        if (asked?.run === run) done();
        await read(folder, run);
    }, [asked, done, read]);

    return {
        waiting, putOff, later: useCallback(() => setPutOff(true), []),
        review, rowsAt, byFile, open, waitingInReview: inReview.length, acceptedInReview: accepted.length,
        start, done, choose, apply, undoRun, showApplied, dismiss, takeBack,
    };
}
