import { useEffect, useRef, useState, type ReactNode } from 'react';
import { CloudUpload, Send } from 'lucide-react';
import { useProgramRequests } from '../connect/requestsStore';
import { useJobs, type Job } from '../jobsStore';
import { amountText, isRoutine, jobName, jobRank, sendingText } from '../jobText';
import styles from './StatusLine.module.css';

/** Work that ends sooner is not shown, so that the line does not flicker. */
const SHOW_AFTER_MS = 1_000;

interface StatusLineProps {
    /** The counts of the shoot, on the left. */
    children: ReactNode;
    /** What else belongs on the right. */
    extras?: ReactNode;
    onOpenActivity: () => void;
}

const isRunning = (job: Job) => job.ended === 0;

// Renders again when the youngest running job has become old enough to be shown.
function useShownJobs(list: Job[]): Job[] {
    const [, setTick] = useState(0);
    const now = Date.now();
    const running = list.filter(isRunning);
    const next = Math.min(...running.map(job => job.started + SHOW_AFTER_MS - now).filter(wait => wait > 0));
    useEffect(() => {
        if (!Number.isFinite(next)) return;
        const timer = setTimeout(() => setTick(t => t + 1), next);
        return () => clearTimeout(timer);
    }, [next, list]);
    return running.filter(job => now - job.started >= SHOW_AFTER_MS)
        .sort((a, b) => jobRank(a.kind) - jobRank(b.kind));
}

// What a screen reader is told: starts, ends and failures, never the numbers.
function useAnnouncement(list: Job[]): string {
    const [text, setText] = useState('');
    const states = useRef(new Map<number, string>());
    useEffect(() => {
        for (const job of list) {
            const before = states.current.get(job.id);
            states.current.set(job.id, job.state);
            if (before === job.state) continue;
            if (isRoutine(job.kind)) continue;
            const name = jobName(job.kind);
            if (job.state === 'running') setText(`${name} started`);
            else if (job.state === 'failed') setText(`${name} failed`);
            else if (job.state === 'partial') setText(`${name} finished with problems`);
            else if (job.state === 'done') setText(`${name} finished`);
            else if (job.state === 'paused') setText(`${name} paused`);
        }
    }, [list]);
    return text;
}

/** The line at the foot of the window: counts, and the most important running work. */
export function StatusLine({ children, extras, onOpenActivity }: StatusLineProps) {
    const { jobs, seen } = useJobs();
    const shown = useShownJobs(jobs);
    const announcement = useAnnouncement(jobs);
    const asked = useProgramRequests().length;
    const trouble = jobs.filter(job => (job.state === 'failed' || job.state === 'partial') && !seen.has(job.id)).pop();
    const [first] = shown;
    // Comes before everything else: that photos are leaving must not be hidden.
    const sending = shown.find(job => job.destination);

    return (
        <footer className={`status-bar ${styles.line}`}>
            <div className={styles.counts}>{children}</div>
            {sending ? (
                <button type="button" className={`${styles.job} ${styles.sending}`} onClick={onOpenActivity}>
                    {sending.destinationNearby
                        ? <Send size={12} strokeWidth={1.5} aria-hidden="true" />
                        : <CloudUpload size={12} strokeWidth={1.5} aria-hidden="true" />}
                    {sendingText(sending)}
                    {shown.length > 1 && ` and ${shown.length - 1} more`}
                </button>
            ) : trouble ? (
                <button type="button" className={`${styles.job} ${styles.failed}`} onClick={onOpenActivity}>
                    {jobName(trouble.kind)} {trouble.state === 'failed' ? 'failed' : 'had problems'}
                </button>
            ) : first && (
                <button type="button" className={styles.job} onClick={onOpenActivity}>
                    {jobName(first.kind)} {amountText(first.done, first.total, first.unit)}
                    {shown.length > 1 && ` and ${shown.length - 1} more`}
                </button>
            )}
            {asked > 0 && (
                <button type="button" className={styles.job} onClick={onOpenActivity}>{asked} waiting for you</button>
            )}
            {extras}
            <span className={styles.hidden} aria-live="polite">{announcement}</span>
        </footer>
    );
}
