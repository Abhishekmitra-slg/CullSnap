import { AlertTriangle } from 'lucide-react';
import { useEffect, type ReactNode } from 'react';
import { StopJob } from '../../wailsjs/go/app/App';
import { markJobsSeen, useJobs, type Job } from '../jobsStore';
import { amountText, jobName, stepText, timeLeftText } from '../jobText';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Progress } from '../ui/Progress/Progress';
import styles from './Activity.module.css';

/** What the window knows about the newest job of a kind and the backend's list does not. */
export interface JobNote {
    detail?: ReactNode;
    action?: { label: string; onClick: () => void };
}

// Ended without trouble, these say nothing worth keeping.
const forgettable = (job: Job) => (job.kind === 'scan' || job.kind === 'thumbnails') && job.state === 'done';

const RESULTS: Record<string, string> = { done: 'Done', partial: 'Done, with problems', failed: 'Failed', cancelled: 'Stopped' };

function Entry({ job, note }: { job: Job; note?: JobNote }) {
    const running = job.ended === 0;
    const name = jobName(job.kind);
    const amount = amountText(job.done, job.total, job.unit);
    return (
        <li className={styles.entry}>
            <div className={styles.title}>
                {(job.state === 'failed' || job.state === 'partial') && (
                    <AlertTriangle className={styles.alert} size={14} aria-hidden="true" />
                )}
                <span>{name}</span>
                {job.dir && <span className={styles.folder} title={job.dir}>{baseName(job.dir)}</span>}
            </div>
            {running ? (
                <>
                    <Progress
                        ai={job.kind === 'analysis'}
                        label={[job.state === 'stopping' ? 'Stopping' : stepText(job.kind, job.step), amount].filter(Boolean).join(' · ') || 'Working'}
                        value={job.total > 0 ? job.done : undefined}
                        max={job.total > 0 ? job.total : undefined}
                    />
                    {job.timeLeft !== null && <div className={styles.detail}>{timeLeftText(job.timeLeft)}</div>}
                </>
            ) : (
                <div className={job.state === 'failed' ? styles.failed : styles.detail}>
                    {job.message || RESULTS[job.state]}
                </div>
            )}
            {note?.detail && <div className={styles.detail}>{note.detail}</div>}
            <div className={styles.buttons}>
                {running && job.canStop && (
                    <Button size="small" busy={job.state === 'stopping'} aria-label={`Stop ${name}`} onClick={() => void StopJob(job.id)}>
                        Stop
                    </Button>
                )}
                {note?.action && <Button size="small" onClick={note.action.onClick}>{note.action.label}</Button>}
            </div>
        </li>
    );
}

/** The work that runs in the background, and what has finished. */
export function Activity({ notes }: { notes: Record<string, JobNote | undefined> }) {
    const { jobs } = useJobs();
    // What is on screen here has been seen.
    useEffect(markJobsSeen, [jobs]);

    const newestOfKind = new Map(jobs.map(job => [job.kind, job.id]));
    const running = jobs.filter(job => job.ended === 0);
    const finished = jobs.filter(job => job.ended > 0 && !forgettable(job)).reverse();
    const entry = (job: Job) => (
        <Entry key={job.id} job={job} note={newestOfKind.get(job.kind) === job.id ? notes[job.kind] : undefined} />
    );

    if (running.length === 0 && finished.length === 0) {
        return <p className={styles.none}>Nothing is running.</p>;
    }
    return (
        <div className={styles.activity}>
            {running.length > 0 && <ul aria-label="Running">{running.map(entry)}</ul>}
            {finished.length > 0 && <ul aria-label="Finished">{finished.map(entry)}</ul>}
        </div>
    );
}
