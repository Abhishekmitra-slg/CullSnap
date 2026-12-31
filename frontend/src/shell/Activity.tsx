import { AlertTriangle } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { PauseJob, RunAIAnalysis, StopJob } from '../../wailsjs/go/app/App';
import { markJobsSeen, useJobs, type Job } from '../jobsStore';
import { amountText, isRoutine, jobName, stepText, timeLeftText } from '../jobText';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Progress } from '../ui/Progress/Progress';
import styles from './Activity.module.css';

/** What the window knows about the newest job of a kind and the backend's list does not. */
export interface JobNote {
    detail?: ReactNode;
    action?: { label: string; onClick: () => void };
}

// Ended without trouble, these say nothing worth keeping. Opening another folder
// cancels them, and nothing else does, so "Stopped" is no trouble either.
const forgettable = (job: Job) => isRoutine(job.kind) && (job.state === 'done' || job.state === 'cancelled');

const RESULTS: Record<string, string> = { done: 'Done', partial: 'Done, with problems', failed: 'Failed', cancelled: 'Stopped' };

// What a running job does now.
function doing(job: Job): string {
    if (job.state === 'stopping') return 'Stopping';
    if (job.state === 'pausing') return 'Pausing';
    // Until the engine is loaded the analysis has no step to name.
    if (job.kind === 'analysis' && !job.step) return 'Starting';
    return stepText(job.kind, job.step);
}

// Starts a paused analysis again. It skips what it has done.
function Continue({ dir, waiting }: { dir: string; waiting: boolean }) {
    const [problem, setProblem] = useState('');
    const [asked, setAsked] = useState(false);
    const start = () => {
        setProblem('');
        setAsked(true);
        RunAIAnalysis(dir)
            .catch((e: unknown) => setProblem(`The analysis could not continue: ${e instanceof Error ? e.message : String(e)}`))
            .finally(() => setAsked(false));
    };
    return (
        <div className={styles.resume}>
            {/* A disabled button gets no focus or tooltip, so the reason is written out. */}
            {waiting && <div className={styles.detail}>Available when the running analysis ends</div>}
            <Button size="small" busy={asked} disabled={waiting} onClick={start}>
                Continue
            </Button>
            {problem && <div className={styles.failed} role="alert">{problem}</div>}
        </div>
    );
}

interface EntryProps {
    job: Job;
    note?: JobNote;
    /** Set on the last run of a folder, if it was paused. */
    resume?: { waiting: boolean };
}

function Entry({ job, note, resume }: EntryProps) {
    const running = job.ended === 0;
    const name = jobName(job.kind);
    const amount = amountText(job.done, job.total, job.unit);
    const pausedAt = ['Paused', amount && `at ${amount}`].filter(Boolean).join(' ');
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
                        label={[doing(job), amount].filter(Boolean).join(' · ') || 'Working'}
                        value={job.total > 0 ? job.done : undefined}
                        max={job.total > 0 ? job.total : undefined}
                    />
                    {/* The line is there before the time is known, so the buttons below it don't move. */}
                    <div className={styles.detail}>{job.timeLeft !== null ? timeLeftText(job.timeLeft) : '\u00a0'}</div>
                </>
            ) : job.state === 'paused' && job.total > 0 ? (
                <Progress ai={job.kind === 'analysis'} paused label={pausedAt} value={job.done} max={job.total} />
            ) : (
                <div className={job.state === 'failed' ? styles.failed : styles.detail}>
                    {job.state === 'paused' ? pausedAt : job.message || RESULTS[job.state]}
                </div>
            )}
            <div className={styles.buttons}>
                {running && job.canPause && job.state === 'running' && (
                    <Button size="small" aria-label={`Pause ${name}`} onClick={() => void PauseJob(job.id)}>
                        Pause
                    </Button>
                )}
                {resume && <Continue dir={job.dir} waiting={resume.waiting} />}
                {running && job.canStop && (
                    <Button size="small" busy={job.state === 'stopping'} aria-label={`Stop ${name}`} onClick={() => void StopJob(job.id)}>
                        Stop
                    </Button>
                )}
                {note?.action && <Button size="small" onClick={note.action.onClick}>{note.action.label}</Button>}
            </div>
            {/* Below the buttons: its text changes with every photo that is described. */}
            {note?.detail && <div className={styles.detail}>{note.detail}</div>}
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
    const analyses = jobs.filter(job => job.kind === 'analysis');
    const lastOfFolder = new Map(analyses.map(job => [job.dir, job.id]));
    const analyzing = analyses.some(job => job.ended === 0);
    const entry = (job: Job) => (
        <Entry
            key={job.id}
            job={job}
            note={newestOfKind.get(job.kind) === job.id ? notes[job.kind] : undefined}
            resume={job.state === 'paused' && lastOfFolder.get(job.dir) === job.id ? { waiting: analyzing } : undefined}
        />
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
