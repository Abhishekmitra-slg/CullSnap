import { AlertTriangle, CloudUpload, Send } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { PauseJob, PausedCloudRun, StopJob } from '../../wailsjs/go/app/App';
import type {PausedCloudRun as BackendPausedCloudRun} from '../backend';
import { capDollars, tokenWords } from '../cloudai/format';
import { cloudChosen, continuePaidRun, requestAnalysis } from '../cloudai/runRequest';
import { reportError } from '../errorLog';
import { markJobsSeen, useJobs, type Job } from '../jobsStore';
import { ON_THIS_COMPUTER } from '../aiWords';
import { amountText, isRoutine, jobName, sendingText, stepText, timeLeftText } from '../jobText';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Progress } from '../ui/Progress/Progress';
import type { RequestEvent } from '../assistant/types';
import { WaitingForYou } from '../connect/WaitingForYou';
import { useProgramRequests } from '../connect/requestsStore';
import { PastRuns } from './PastRuns';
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

// What a running job does now, and for a step of an analysis that sends nothing, where.
function doing(job: Job): string {
    if (job.state === 'stopping') return 'Stopping';
    if (job.state === 'pausing') return 'Pausing';
    // Until the engine is loaded the analysis has no step to name.
    if (job.kind === 'analysis' && !job.step) return 'Starting';
    const step = stepText(job.kind, job.step);
    return step && `${step} · ${ON_THIS_COMPUTER}`;
}

function continueLabel(cloud: boolean, paid: BackendPausedCloudRun | null): string {
    if (!cloud) return 'Continue';
    // The sheet opens, to confirm a new run.
    if (!paid?.canContinue) return 'Continue…';
    if (paid.priced) return `Continue · up to ${capDollars(paid.leftUSD)}`;
    return paid.leftTokens > 0 ? `Continue · up to ${tokenWords(paid.leftTokens)} tokens` : 'Continue';
}

// Goes on with a paused or partly done analysis. It skips what it has done.
function Continue({ dir, waiting }: { dir: string; waiting: boolean }) {
    const [problem, setProblem] = useState('');
    const [asked, setAsked] = useState(false);
    const [cloud, setCloud] = useState(false);
    const [paid, setPaid] = useState<BackendPausedCloudRun | null>(null);
    // Again when another run has ended: it can have used up the month's budget.
    useEffect(() => {
        let gone = false;
        (async () => {
            const chosen = await cloudChosen();
            const found = chosen ? await PausedCloudRun(dir) : null;
            if (gone) return;
            setCloud(chosen);
            setPaid(found ?? null);
        })().catch(e => reportError('activity: paused run', e));
        return () => { gone = true; };
    }, [dir, waiting]);

    const start = async () => {
        setProblem('');
        setAsked(true);
        const request = { scope: 'missing', forgetPeople: false } as const;
        try {
            if (cloud && paid?.canContinue) {
                try {
                    await continuePaidRun(dir);
                    return;
                } catch (e) {
                    // It can't go on as confirmed, so a new run is asked about.
                    reportError('activity: continue paid run', e);
                    setPaid(null);
                }
            }
            await requestAnalysis(dir, request);
        } catch (e) {
            setProblem(`The analysis could not continue: ${e instanceof Error ? e.message : String(e)}`);
        } finally {
            setAsked(false);
        }
    };
    return (
        <div className={styles.resume}>
            {/* A disabled button gets no focus or tooltip, so the reason is written out. */}
            {waiting && <div className={styles.detail}>Available when the running analysis ends</div>}
            <Button size="small" busy={asked} disabled={waiting} onClick={() => void start()}>
                {continueLabel(cloud, paid)}
            </Button>
            {problem && <div className={styles.failed} role="alert">{problem}</div>}
        </div>
    );
}

interface EntryProps {
    job: Job;
    note?: JobNote;
    /** Set on the last run of a folder, if it was paused or done only in part. */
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
                    <div className={styles.progress}>
                        {job.destination && (job.destinationNearby
                            ? <Send size={14} strokeWidth={1.5} aria-hidden="true" />
                            : <CloudUpload size={14} strokeWidth={1.5} aria-hidden="true" />)}
                        <Progress
                            ai={job.kind === 'analysis'}
                            // While sending, the count has its own line, so that it doesn't break apart.
                            label={job.destination ? sendingText({ ...job, total: 0 }) : [doing(job), amount].filter(Boolean).join(' · ') || 'Working'}
                            value={job.total > 0 ? job.done : undefined}
                            max={job.total > 0 ? job.total : undefined}
                        />
                    </div>
                    {job.destination && amount && <div className={`${styles.detail} ${styles.count}`}>{amount}</div>}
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
export function Activity({ notes, folder = '', onShowPhotos, onReview }: {
    notes: Record<string, JobNote | undefined>;
    folder?: string;
    onShowPhotos: (paths: string[]) => boolean;
    /** Opens the usual dialog for what a connected program asks for. */
    onReview: (request: RequestEvent) => void;
}) {
    const { jobs } = useJobs();
    useEffect(markJobsSeen, [jobs]);
    const asked = useProgramRequests().length;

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
            resume={(job.state === 'paused' || job.state === 'partial') && lastOfFolder.get(job.dir) === job.id ? { waiting: analyzing } : undefined}
        />
    );

    return (
        <div className={styles.activity}>
            <WaitingForYou onReview={onReview} />
            {asked === 0 && running.length === 0 && finished.length === 0 && <p className={styles.none}>Nothing is running.</p>}
            {running.length > 0 && <ul aria-label="Running">{running.map(entry)}</ul>}
            {finished.length > 0 && <ul aria-label="Finished">{finished.map(entry)}</ul>}
            {/* The newest end, because the list of finished jobs stops growing. */}
            <PastRuns revision={Math.max(0, ...jobs.map(job => job.ended))} folder={folder} analyzing={analyzing} onShowPhotos={onShowPhotos} />
        </div>
    );
}
