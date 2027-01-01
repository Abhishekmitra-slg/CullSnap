import { useEffect, useRef, useState } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { GetPhotoHistory } from '../../wailsjs/go/app/App';
import type {HistoryLine} from '../backend';
import { reportError } from '../errorLog';
import { Button } from '../ui/Button/Button';
import { actionText, sourceText, timeText } from './history';
import styles from './InfoTab.module.css';

/** How many lines are shown before "Show earlier". */
const FIRST = 3;
/** How many lines one call returns, as the backend has it. */
const PAGE = 50;

interface Loaded {
    lines: HistoryLine[];
    /** Whether the backend may have older ones. */
    more: boolean;
}

/** What AI did to the photo, and who. Closed at first, and nothing is read while it is. */
export function AIHistory({ path, revision }: { path: string; revision: string }) {
    const [open, setOpen] = useState(false);
    const [all, setAll] = useState(false);
    const [loaded, setLoaded] = useState<Loaded | null>(null);
    const [failed, setFailed] = useState(false);
    // Counts the reads of the newest lines, so that an older answer can tell it is late.
    const reads = useRef(0);

    useEffect(() => {
        if (!open) return;
        let cancelled = false;
        reads.current++;
        void (async () => {
            try {
                const lines = await GetPhotoHistory(path, 0) ?? [];
                if (cancelled) return;
                setFailed(false);
                setLoaded({ lines, more: lines.length === PAGE });
            } catch (e) {
                reportError('photo history', e);
                if (!cancelled) setFailed(true);
            }
        })();
        return () => { cancelled = true; };
    }, [open, path, revision]);

    const earlier = async () => {
        if (!loaded) return;
        // The first press shows what is here already.
        if (!all && loaded.lines.length > FIRST) {
            setAll(true);
            return;
        }
        const asked = reads.current;
        try {
            const lines = await GetPhotoHistory(path, loaded.lines[loaded.lines.length - 1].id) ?? [];
            setAll(true);
            setFailed(false);
            // Older lines belong to the list they were asked for, not to a newer one.
            setLoaded(current => current === loaded
                ? { lines: [...loaded.lines, ...lines], more: lines.length === PAGE }
                : current);
        } catch (e) {
            reportError('photo history', e);
            if (asked === reads.current) setFailed(true);
        }
    };

    const shown = loaded ? (all ? loaded.lines : loaded.lines.slice(0, FIRST)) : [];
    const hidden = loaded ? loaded.lines.length > shown.length || loaded.more : false;
    const Chevron = open ? ChevronDown : ChevronRight;
    return (
        <section className={styles.section} aria-label="AI on this photo">
            <h3 className={styles.title}>
                <button type="button" className={styles.disclosure} aria-expanded={open} onClick={() => setOpen(!open)}>
                    <Chevron size={14} strokeWidth={1.5} aria-hidden />
                    AI on this photo
                </button>
            </h3>
            {open && failed && <p className={styles.quiet}>The record of this photo could not be read.</p>}
            {open && loaded && loaded.lines.length === 0 && <p className={styles.quiet}>Nothing recorded</p>}
            {open && shown.length > 0 && (
                <ul className={styles.history}>
                    {shown.map(line => (
                        <li key={line.id}>
                            <span>{actionText(line)}</span>
                            <span className={styles.quiet}>{sourceText(line)} · {timeText(line.at)}</span>
                        </li>
                    ))}
                </ul>
            )}
            {open && hidden && <Button size="small" kind="quiet" onClick={() => void earlier()}>Show earlier</Button>}
        </section>
    );
}
