import {useEffect, useState} from 'react';
import {DeclineAgentRequest} from '../../wailsjs/go/app/App';
import type {RequestEvent} from '../assistant/types';
import {visible} from '../assistant/parseMarkdown';
import {reportError} from '../errorLog';
import {baseName} from '../paths';
import {Button} from '../ui/Button/Button';
import {toast} from '../ui/Toast/toast';
import {useProgramRequests} from './requestsStore';
import styles from './WaitingForYou.module.css';

const MINUTE = 60_000;

// Whole minutes or hours, which is as exact as anyone needs here.
function span(ms: number): string {
    const minutes = Math.max(1, Math.round(ms / MINUTE));
    if (minutes < 60) return minutes === 1 ? '1 minute' : `${minutes} minutes`;
    const hours = Math.round(minutes / 60);
    return hours === 1 ? '1 hour' : `${hours} hours`;
}

function when(request: RequestEvent, now: number): string {
    const parts = [];
    // A folder that is asked to be opened is named in full: the title has its last part only.
    const folder = request.kind === 'open' ? request.files?.[0] ?? '' : baseName(request.folder);
    if (folder) parts.push(visible(folder));
    const made = Date.parse(request.made ?? '');
    if (!Number.isNaN(made)) parts.push(now - made < MINUTE ? 'just now' : `${span(now - made)} ago`);
    const ends = Date.parse(request.ends ?? '');
    if (!Number.isNaN(ends)) parts.push(`waits ${span(ends - now).replace(' ', ' more ')}`);
    return parts.join(' · ');
}

/**
 * What connected programs ask the person to do, shown only while something
 * waits. A program has no conversation, so its cards are in Activity. Nothing
 * here takes the focus, so that Enter can't act on a card nobody chose.
 */
export function WaitingForYou({onReview}: {onReview: (request: RequestEvent) => void}) {
    const requests = useProgramRequests();
    const [now, setNow] = useState(Date.now);
    const waiting = requests.length > 0;
    useEffect(() => {
        if (!waiting) return;
        setNow(Date.now());
        const timer = setInterval(() => setNow(Date.now()), MINUTE / 2);
        return () => clearInterval(timer);
    }, [waiting, requests]);

    const decline = async (request: RequestEvent) => {
        try {
            await DeclineAgentRequest(request.id);
            // CullSnap refuses the same kind of step for an hour after a "no".
            toast.show({title: `Declined. ${visible(request.from ?? '')} can ask again in an hour.`, kind: 'info'});
        } catch (e) {
            reportError('activity: decline', e);
            toast.show({title: 'The request could not be declined', detail: String(e), kind: 'error'});
        }
    };

    if (!waiting) return null;
    return (
        <section className={styles.waiting} aria-label="Waiting for you">
            <h3>Waiting for you · {requests.length}</h3>
            <ul>
                {requests.map(r => (
                    <li key={r.id}>
                        <p className={styles.title}>{visible(r.title)}</p>
                        <p className={styles.note}>{when(r, now)}</p>
                        {r.reason && <p className={styles.note}>{visible(r.from ?? '')}’s reason: {visible(r.reason)}</p>}
                        <div className={styles.actions}>
                            <Button size="small" onClick={() => onReview(r)}>{r.kind === 'open' ? 'Open folder' : 'Review…'}</Button>
                            <Button size="small" kind="quiet" onClick={() => void decline(r)}>
                                Decline
                            </Button>
                        </div>
                    </li>
                ))}
            </ul>
        </section>
    );
}
