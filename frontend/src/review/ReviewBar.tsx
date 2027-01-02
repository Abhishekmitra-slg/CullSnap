// The bars of a review: what is reviewed and its keys above the photos, and what
// to do with it below them.
import {useEffect, useEffectEvent} from 'react';
import {suggests} from '../assistant/sentences';
import type {ProposalEvent} from '../assistant/types';
import {Button} from '../ui/Button/Button';
import {Kbd} from '../ui/Kbd/Kbd';
import styles from './review.module.css';

export function ReviewHead({by, count, onLeaveOut, onDone}: {by: string; count: number; onLeaveOut: () => void; onDone: () => void}) {
    // Backspace is a key of the review alone, so it is listened for only here.
    const key = useEffectEvent((e: KeyboardEvent) => {
        if (e.key !== 'Backspace' && e.key !== 'Delete') return;
        if (e.metaKey || e.ctrlKey || e.altKey || e.repeat || e.defaultPrevented) return;
        const target = e.target instanceof Element ? e.target : null;
        if (target?.closest('input, textarea, select, [contenteditable="true"]')) return;
        if (document.querySelector('[aria-modal="true"]')) return;
        e.preventDefault();
        onLeaveOut();
    });
    useEffect(() => {
        const listener = (e: KeyboardEvent) => key(e);
        window.addEventListener('keydown', listener);
        return () => window.removeEventListener('keydown', listener);
    }, []);

    return (
        <div className={styles.head} role="region" aria-label="Review">
            <p className={styles.title} role="status">
                Reviewing {count.toLocaleString('en-US')} {count === 1 ? 'suggestion' : 'suggestions'} from {by}
            </p>
            <p className={styles.keys}><Kbd keys="enter" /> accept · <Kbd keys="Backspace" /> leave out</p>
            <Button size="small" onClick={onDone}>Done</Button>
        </div>
    );
}

/** Says that suggestions wait, where no card of a conversation is on screen. */
export function WaitingBar({proposal, more, onReview, onLater}: {
    proposal: ProposalEvent & {by: string}; more: number; onReview: () => void; onLater: () => void;
}) {
    return (
        <div className={styles.head} role="region" aria-label="Suggestions">
            <p className={styles.title} role="status">
                {suggests(proposal.by, proposal)}
                {more > 0 && ` ${more.toLocaleString('en-US')} more ${more === 1 ? 'set is' : 'sets are'} waiting.`}
            </p>
            <Button size="small" onClick={onReview}>Review</Button>
            {/* No "Dismiss" here: a whole set is not thrown away from a bar nobody opened. */}
            <Button size="small" kind="quiet" onClick={onLater}>Later</Button>
        </div>
    );
}

export function ReviewFoot({accepted, onApply, onDismiss}: {accepted: number; onApply: () => void; onDismiss: () => void}) {
    return (
        <div className={styles.foot}>
            <Button size="small" kind="primary" disabled={accepted === 0} onClick={onApply}>
                Apply {accepted.toLocaleString('en-US')}
            </Button>
            <Button size="small" kind="quiet" onClick={onDismiss}>Dismiss</Button>
        </div>
    );
}
