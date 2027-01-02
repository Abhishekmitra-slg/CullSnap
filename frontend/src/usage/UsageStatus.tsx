import {useState} from 'react';
import {Gauge, TriangleAlert} from 'lucide-react';
import {StopJob} from '../../wailsjs/go/app/App';
import type {AIBudget, AIUsageLine} from '../backend';
import {money, tokens} from '../cloudai/format';
import {reportError} from '../errorLog';
import {useJobs} from '../jobsStore';
import {Button} from '../ui/Button/Button';
import {Popover} from '../ui/Popover/Popover';
import {budgetShare, costText, summarize, summaryText, WARN_AT} from './summary';
import {reloadUsage, useUsage} from './usageStore';
import styles from './usage.module.css';

interface UsageStatusProps {
    /** Whether AI scoring is on. Off and nothing used, the item is not there. */
    aiEnabled: boolean;
    onOpenSettings: () => void;
}

const figures = (line: AIUsageLine) => `${tokens(line.totalTokens)} tokens · ${costText(line)}`;

function Budget({budget}: {budget: AIBudget}) {
    const share = budgetShare(budget);
    const text = budget.limitUSD > 0
        ? `${money(budget.spentUSD)} of ${money(budget.limitUSD)}`
        : `${tokens(budget.spentTokens)} of ${tokens(budget.limitTokens)} tokens`;
    return (
        <div className={styles.budget}>
            <span>{budget.source} budget: {text}</span>
            <progress aria-label={`${budget.source} budget used`} className={share >= WARN_AT ? styles.full : styles.bar}
                max={1} value={Math.min(share, 1)} />
        </div>
    );
}

// The run that is going on can be stopped here, as in Activity.
function ActiveRun({line}: {line: AIUsageLine}) {
    const {jobs} = useJobs();
    const job = jobs.find(j => j.kind === 'analysis' && j.ended === 0 && j.destination);
    return (
        <div className={styles.row}>
            <span>This run: {figures(line)}</span>
            {job && (
                <Button size="small" onClick={() => {
                    Promise.resolve(StopJob(job.id)).catch(e => reportError('usage: stop', e));
                }}>Stop</Button>
            )}
        </div>
    );
}

/** "AI this month" at the end of the status line, with the details on a click. */
export function UsageStatus({aiEnabled, onOpenSettings}: UsageStatusProps) {
    const usage = useUsage();
    const [open, setOpen] = useState(false);
    const summary = summarize(usage, aiEnabled);
    if (!usage || !summary) return null;

    return (
        <Popover open={open} title="AI use this month"
            onOpenChange={next => {
                setOpen(next);
                if (next) void reloadUsage();
            }}
            triggerClassName={styles.item}
            // Holds the words on the button, so that saying them finds it.
            label={`AI this month ${summaryText(summary)}`}
            trigger={<>
                <Gauge size={12} strokeWidth={1.5} aria-hidden="true" />
                <span className={styles.lead}>AI this month </span>
                {summary.tokens && <span>{summary.tokens}</span>}
                {summary.tokens && summary.amount && <span aria-hidden="true">·</span>}
                {summary.warn && <TriangleAlert className={styles.warn} size={12} strokeWidth={1.5} aria-hidden="true" />}
                {summary.amount && <span className={summary.warn ? styles.warn : undefined}>{summary.amount}</span>}
            </>}>
            {usage.lines.length === 0 && <p className={styles.muted}>Nothing used yet.</p>}
            {usage.lines.map(line => (
                <div key={`${line.kind} ${line.sourceID} ${line.model}`} className={styles.row}>
                    <span className={styles.source}>
                        <span>{line.source}</span>
                        {line.model && <span className={styles.muted}>{line.model}</span>}
                    </span>
                    <span className={styles.figures}>{figures(line)}</span>
                </div>
            ))}
            {usage.budgets.map(budget => <Budget key={budget.sourceID} budget={budget} />)}
            {usage.running
                ? <ActiveRun line={usage.running} />
                : usage.lastRun && <div className={styles.row}><span>{usage.lastRun.free ? 'Last run' : 'Last paid run'}: {figures(usage.lastRun)}</span></div>}
            <Button kind="quiet" size="small" className={styles.more} onClick={() => {
                setOpen(false);
                onOpenSettings();
            }}>All use and budgets</Button>
        </Popover>
    );
}
