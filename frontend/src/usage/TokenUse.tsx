import {useEffect, useState} from 'react';
import {GetAIUsage} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {reportError} from '../errorLog';
import {useBackendEvent} from '../hooks/useBackendEvent';
import {Select} from '../ui/Select/Select';
import {costText} from './summary';
import styles from './usage.module.css';

const monthName = (month: string) => {
    const [year, number] = month.split('-').map(Number);
    return new Date(year, number - 1, 1).toLocaleDateString('en-US', {month: 'long', year: 'numeric'});
};

const when = (seconds: number) => new Date(seconds * 1000).toLocaleString('en-US',
    {month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit'});

// An engine that tells only a total must not read as one that took nothing in.
const split = (n: number, line: app.AIUsageLine) =>
    line.inputTokens === 0 && line.totalTokens > 0 ? '—' : n.toLocaleString('en-US');

type Row = app.AIUsageLine & {key: string; label: string; source2?: string};

// A run has its date first, and what it went to beside it.
function Table({caption, first, second, rows}: {caption: string; first: string; second?: string; rows: Row[]}) {
    return (
        <table className={styles.table}>
            <caption>{caption}</caption>
            <thead>
                <tr>
                    <th scope="col">{first}</th>
                    {second && <th scope="col" className={styles.text}>{second}</th>}
                    {['Requests', 'Descriptions', 'Tokens in', 'Out', 'Total', 'Cost'].map(head => <th key={head} scope="col">{head}</th>)}
                </tr>
            </thead>
            <tbody>
                {rows.map(row => (
                    <tr key={row.key}>
                        <th scope="row">{row.label}</th>
                        {second && <td className={styles.text}>{row.source2}</td>}
                        {/* Of this computer only what a step of a run used is recorded. */}
                        <td>{row.kind === 'local' ? '—' : row.requests.toLocaleString('en-US')}</td>
                        <td>{row.photos.toLocaleString('en-US')}</td>
                        <td>{split(row.inputTokens, row)}</td>
                        <td>{split(row.outputTokens, row)}</td>
                        <td>{row.totalTokens.toLocaleString('en-US')}</td>
                        <td>{costText(row)}</td>
                    </tr>
                ))}
            </tbody>
        </table>
    );
}

const name = (line: app.AIUsageLine) => line.model ? `${line.source} · ${line.model}` : line.source;

/** Settings, "Token use": every count of a month, and its runs. */
export function TokenUse() {
    const [month, setMonth] = useState('');
    const [usage, setUsage] = useState<app.AIUsage | null>(null);
    const [changes, setChanges] = useState(0);
    useBackendEvent('ai:usage', () => setChanges(n => n + 1));
    useEffect(() => {
        let stale = false;
        GetAIUsage(month)
            .then(found => { if (!stale && found) setUsage(found); })
            .catch(e => reportError('usage: settings', e));
        return () => { stale = true; };
    }, [month, changes]);
    if (!usage) return null;

    return (
        <div className={styles.section}>
            <div className={styles.month}>
                <Select label="Month" value={usage.month} onChange={setMonth}
                    options={usage.months.map(value => ({value, label: monthName(value)}))} />
            </div>
            {usage.lines.length === 0 ? <div className={styles.muted}>No AI was used in this month.</div> : (
                <Table caption="By source" first="Source" rows={usage.lines.map(line => (
                    {...line, key: `${line.kind} ${line.sourceID} ${line.model}`, label: name(line)}
                ))} />
            )}
            {usage.runs.length > 0 && (
                <Table caption="Runs of providers" first="Run" second="Source" rows={usage.runs.map((run, i) => (
                    {...run, key: `${i}`, label: when(run.ended), source2: name(run)}
                ))} />
            )}
        </div>
    );
}
