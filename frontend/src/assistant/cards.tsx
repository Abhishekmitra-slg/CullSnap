// The cards of a conversation: one sentence and few buttons. None takes the
// focus by itself, and none can open or answer a dialog on its own.
import type {ReactNode} from 'react';
import {Button} from '../ui/Button/Button';
import {cautions, continueWith, limitReached, markedItself, suggests} from './sentences';
import {visible} from './parseMarkdown';
import type {LimitEvent, ProposalEvent, RequestEvent} from './types';
import styles from './assistant.module.css';

export function Card({label, children, actions}: {label: string; children: ReactNode; actions?: ReactNode}) {
    return (
        <section className={styles.card} aria-label={label}>
            {children}
            {actions && <div className={styles.actions}>{actions}</div>}
        </section>
    );
}

export interface ProposalActions {
    // A button whose action is missing is not there.
    onReview?: (run: number) => void;
    onApplyAll?: (run: number) => void;
    onDismiss?: (run: number) => void;
    onUndo?: (run: number) => void;
    onShow?: (run: number) => void;
    /** Takes back what the assistant marked itself. */
    onTakeBack?: (run: number) => void;
}

export function ProposalCard({name, proposal: p, actions, reviewing}: {
    name: string; proposal: ProposalEvent; actions: ProposalActions;
    /** This one is being reviewed in the grid, which has the main button then. */
    reviewing?: boolean;
}) {
    const small = (label: string, run: ((run: number) => void) | undefined, kind: 'primary' | 'quiet' = 'quiet') =>
        // Keyed, so that the focus on "Review" does not become focus on "Undo".
        run && <Button key={label} size="small" kind={kind} onClick={() => run(p.run)}>{label}</Button>;
    let buttons: ReactNode = null;
    if (p.state === 'open') {
        buttons = <>
            {reviewing ? <span className={styles.note}>Reviewing…</span> : small('Review', actions.onReview, 'primary')}
            {small('Apply all', actions.onApplyAll)}
            {small('Dismiss', actions.onDismiss)}
        </>;
    } else if (p.state === 'applied') {
        buttons = <>
            {small('Undo', actions.onUndo)}
            {small('Show them', actions.onShow)}
        </>;
    }
    const marked = p.marked ?? 0;
    // A card of nothing but the assistant's own marks suggests nothing.
    const own = p.state === 'marked' || p.state === 'taken_back';
    if (marked > 0) {
        buttons = <>
            {buttons}
            {p.state !== 'applied' && small('Show them', actions.onShow)}
            {small('Undo these marks', actions.onTakeBack)}
        </>;
    }
    return (
        <Card label={own ? 'Marks' : 'Suggestions'} actions={buttons}>
            {!own && <p className={styles.suggestion}>{suggests(name, p)}</p>}
            {marked > 0 && <p className={own ? styles.suggestion : styles.note}>{markedItself(name, marked)}</p>}
            {p.state === 'taken_back' && <p className={styles.suggestion}>The marks {name} set were taken back.</p>}
            {p.state === 'open' && cautions(p).map(line => <p key={line} className={styles.note}>{line}</p>)}
            {p.state === 'applied' && <p className={styles.note}>Applied {(p.applied ?? 0).toLocaleString('en-US')}</p>}
            {p.state === 'dismissed' && <p className={styles.note}>Dismissed</p>}
            {p.state === 'outdated' && <p className={styles.note}>Nothing is left to apply</p>}
        </Card>
    );
}

export function ShowCard({name, files, onShow}: {name: string; files: readonly string[]; onShow?: (files: readonly string[]) => void}) {
    const count = files.length === 1 ? '1 photo' : `${files.length.toLocaleString('en-US')} photos`;
    return (
        <Card label="Photos" actions={onShow && <Button size="small" onClick={() => onShow(files)}>Show {files.length === 1 ? 'it' : 'them'}</Button>}>
            <p>{name} offers to show {count}.</p>
        </Card>
    );
}

export interface RequestActions {
    /** Opens the usual dialog or sheet; the person decides there. */
    onOpen?: (request: RequestEvent) => void;
    onDecline?: (id: string) => void;
}

export function RequestsCard({name, requests, actions}: {name: string; requests: readonly RequestEvent[]; actions: RequestActions}) {
    return (
        <Card label={`Requests of ${name}`}>
            <ul className={styles.requests}>
                {requests.map(r => (
                    <li key={r.id}>
                        <p>{visible(r.title)}</p>
                        {r.reason && <p className={styles.note}>{name}’s reason: {visible(r.reason)}</p>}
                        {r.state === 'open' ? (
                            <div className={styles.actions}>
                                {actions.onOpen && <Button size="small" onClick={() => actions.onOpen!(r)}>{r.kind === 'open' ? 'Open folder' : 'Review…'}</Button>}
                                {actions.onDecline && <Button size="small" kind="quiet" onClick={() => actions.onDecline!(r.id)}>Decline</Button>}
                            </div>
                        ) : <p className={styles.note}>{r.outcome}</p>}
                    </li>
                ))}
            </ul>
        </Card>
    );
}

export function LimitCard({name, limit, onContinue}: {name: string; limit: LimitEvent; onContinue?: () => void}) {
    return (
        <Card label="Limit reached" actions={onContinue && limit.what !== 'month' && <Button size="small" onClick={onContinue}>{continueWith(limit)}</Button>}>
            <p>{limitReached(name, limit)}</p>
        </Card>
    );
}
