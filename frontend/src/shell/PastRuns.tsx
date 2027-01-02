import { ChevronDown, ChevronRight } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { GetAIRuns, GetRunPhotos } from '../../wailsjs/go/app/App';
import { OWN_MODELS } from '../aiWords';
import type {RunLine} from '../backend';
import { aboutDollars, tokenWords } from '../cloudai/format';
import { reportError } from '../errorLog';
import { timeText } from '../inspector/history';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import styles from './Activity.module.css';

/** How many runs one call returns, as the backend has it. */
const PAGE = 50;

const KINDS: Record<string, string> = {
    score: 'Scoring', describe: 'Describing', rank: 'Comparing', turn: 'Assistant', connection: 'Connected program',
};

// How a run ended, where that says more than "it was done".
const OUTCOMES: Record<string, string> = {
    partial: 'Done, with problems', stopped: 'Stopped', limit: 'Stopped at the limit', failed: 'Failed', '': 'Did not finish',
};

function who({ source, name, model }: RunLine): string {
    if (source === 'own') return OWN_MODELS;
    return source === 'provider' ? [name, model].filter(Boolean).join(' ') : name;
}

// What the run used: money where it is known, else the tokens, else nothing.
function used({ costUSD, costKnown, tokens, countedLater }: RunLine): string {
    // Paused and continued: the two parts share one count.
    if (countedLater) return 'counted with the continued run';
    if (costKnown && costUSD > 0) return aboutDollars(costUSD);
    return tokens > 0 ? `${tokenWords(tokens)} tokens` : '';
}

const detail = (run: RunLine) => [
    who(run),
    `${run.photos} ${run.photos === 1 ? 'photo' : 'photos'}`,
    used(run),
    timeText(run.at),
].filter(Boolean).join(' · ');

export interface PastRunsProps {
    /** Changes when work has ended, so that the list is read again. */
    revision: number;
    /** The open folder: an answer about photos that arrives after it changed is dropped. */
    folder: string;
    /** Whether an analysis is running: its runs have not ended yet. */
    analyzing: boolean;
    /** Shows these photos of the open folder. It reports false if none of them is in it. */
    onShowPhotos: (paths: string[]) => boolean;
}

/** What AI did before, run by run. Closed at first, and nothing is read while it is. */
export function PastRuns({ revision, folder, analyzing, onShowPhotos }: PastRunsProps) {
    const [open, setOpen] = useState(false);
    const [runs, setRuns] = useState<RunLine[] | null>(null);
    const [more, setMore] = useState(false);
    const [failed, setFailed] = useState(false);
    const [none, setNone] = useState({ run: 0, folder: '' });
    // What is open and shown by the time an answer arrives, and which press it answers.
    const latest = useRef({ folder, onShowPhotos });
    useEffect(() => { latest.current = { folder, onShowPhotos }; });
    const presses = useRef(0);
    // Counts the reads of the newest runs, so that an older answer can tell it is late.
    const reads = useRef(0);

    useEffect(() => {
        if (!open) return;
        let cancelled = false;
        reads.current++;
        (async () => {
            try {
                const lines = await GetAIRuns(0) ?? [];
                if (cancelled) return;
                setRuns(lines);
                setMore(lines.length === PAGE);
                setFailed(false);
            } catch (e) {
                reportError('past runs', e);
                if (!cancelled) setFailed(true);
            }
        })();
        return () => { cancelled = true; };
    }, [open, revision]);

    const earlier = async () => {
        if (!runs || runs.length === 0) return;
        const asked = reads.current;
        try {
            const lines = await GetAIRuns(runs[runs.length - 1].id) ?? [];
            if (asked !== reads.current) return;
            setRuns([...runs, ...lines]);
            setMore(lines.length === PAGE);
            setFailed(false);
        } catch (e) {
            reportError('past runs', e);
            if (asked === reads.current) setFailed(true);
        }
    };

    const show = async (run: number) => {
        setNone({ run: 0, folder: '' });
        const press = ++presses.current;
        const asked = latest.current.folder;
        try {
            const paths = await GetRunPhotos(run) ?? [];
            if (press !== presses.current || latest.current.folder !== asked) return;
            if (!latest.current.onShowPhotos(paths)) setNone({ run, folder: asked });
        } catch (e) {
            reportError('photos of a run', e);
            setFailed(true);
        }
    };

    const shown = (runs ?? []).filter(run => run.outcome !== '' || !analyzing);
    const Chevron = open ? ChevronDown : ChevronRight;
    return (
        <section aria-label="Earlier AI work">
            <h3 className={styles.past}>
                <button type="button" className={styles.disclosure} aria-expanded={open} onClick={() => setOpen(!open)}>
                    <Chevron size={14} strokeWidth={1.5} aria-hidden />
                    Earlier AI work
                </button>
            </h3>
            {open && failed && <p className={styles.none} role="alert">The record could not be read.</p>}
            {open && runs && shown.length === 0 && <p className={styles.none}>Nothing recorded</p>}
            {open && shown.length > 0 && (
                <ul>
                    {shown.map(run => (
                        <li key={run.id} className={styles.entry}>
                            <div className={styles.title}>
                                <span>{KINDS[run.kind] ?? run.kind}</span>
                                {run.folder && <span className={styles.folder} title={run.folder}>{baseName(run.folder)}</span>}
                            </div>
                            <div className={styles.detail}>{detail(run)}</div>
                            {OUTCOMES[run.outcome] && <div className={styles.detail}>{OUTCOMES[run.outcome]}</div>}
                            {run.photos > 0 && (
                                <div className={styles.buttons}>
                                    <Button size="small" onClick={() => void show(run.id)}>Show these photos</Button>
                                </div>
                            )}
                            {none.run === run.id && none.folder === folder && <div className={styles.detail} role="status">None of them are in the open folder.</div>}
                        </li>
                    ))}
                </ul>
            )}
            {open && more && <div className={styles.more}><Button size="small" kind="quiet" onClick={() => void earlier()}>Show earlier</Button></div>}
        </section>
    );
}
