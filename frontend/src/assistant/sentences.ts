// The sentences of the conversation, made from facts.
import type {LimitEvent, ProposalEvent, StepAction, StepEvent, Usage} from './types';

const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`;

const DONE: Record<StepAction, string> = {look: 'Looked at', read: 'Read about', suggest: 'Suggested marks for', mark: 'Marked', other: 'Worked on'};
const DOING: Record<StepAction, string> = {look: 'Looking at', read: 'Reading about', suggest: 'Suggesting marks for', mark: 'Marking', other: 'Working on'};

/** "Looked at 38 photos": the finished steps of one block, by what they did. */
export function stepsDone(steps: readonly StepEvent[]): string {
    const totals = new Map<StepAction, number>();
    for (const step of steps) {
        if (step.done) totals.set(step.action, (totals.get(step.action) ?? 0) + step.photos);
    }
    return [...totals].map(([action, photos]) =>
        photos ? `${DONE[action]} ${count(photos, 'photo')}` : action === 'look' || action === 'read' ? 'Looked around' : 'Worked on a step',
    ).join(' · ');
}

/** What the assistant is doing now. */
export function doing(name: string, step: StepEvent | undefined): string {
    if (!step) return `Waiting for ${name}…`;
    return step.photos ? `${DOING[step.action]} ${count(step.photos, 'photo')}…` : 'Working…';
}

export function suggests(name: string, p: ProposalEvent): string {
    const parts = [
        p.picks && count(p.picks, 'pick'), p.rejects && count(p.rejects, 'reject'), p.ratings && count(p.ratings, 'rating'),
    ].filter(Boolean);
    return parts.length ? `${name} suggests ${parts.join(', ')}.` : `${name} suggests no changes.`;
}

export function markedItself(name: string, marked: number): string {
    return `${name} marked ${count(marked, 'photo')} itself.`;
}

/** What the person should know before applying. */
export function cautions(p: ProposalEvent): string[] {
    const out: string[] = [];
    if (p.changed) out.push(`${count(p.changed, 'photo')} you have marked since ${p.changed === 1 ? 'is left as it is' : 'are left as they are'}.`);
    if (p.yours === 1) out.push('1 more is for a photo you had marked before. It is applied only if you accept it in the review.');
    if (p.yours > 1) {
        out.push(`${p.yours.toLocaleString('en-US')} more are for photos you had marked before. They are applied only if you accept them in the review.`);
    }
    return out;
}

const dollars = (cents: number) => `$${(cents / 100).toFixed(2)}`;

export function limitReached(name: string, {what, limit, provider}: LimitEvent): string {
    switch (what) {
        case 'budget': return limit
            ? `This conversation has reached its limit of ${dollars(limit)}. Suggestions made so far are kept.`
            : 'This conversation has reached its limit. Suggestions made so far are kept.';
        case 'month': return `This month’s budget for ${provider} is used up. Change it in Settings under AI. Suggestions made so far are kept.`;
        case 'calls': return `${name} has reached its limit of steps.`;
        case 'pictures': return `${name} has reached its limit of pictures.`;
        case 'suggestions': return `${name} has reached its limit of suggestions for one answer.`;
        case 'time': return `${name} worked as long as one answer may take.`;
    }
}

/** What the button after a limit allows. */
export function continueWith({what, more, limit}: LimitEvent): string {
    const n = more.toLocaleString('en-US');
    switch (what) {
        case 'budget': return limit ? `Raise the limit to ${dollars(limit + more)}` : 'Raise the limit';
        case 'month': return '';
        case 'calls': return `Continue with ${n} more steps`;
        case 'pictures': return `Continue with ${n} more pictures`;
        case 'suggestions': return `Continue with ${n} more suggestions`;
        case 'time': return `Continue for ${n} more minutes`;
    }
}

export function limitsUsed(u: Usage): string {
    return `${u.calls} of ${count(u.maxCalls, 'step')} · ${u.pictures} of ${count(u.maxPictures, 'picture')}`;
}

/** What a conversation with CullSnap's own assistant has cost of what it may. */
export function costSoFar({spent, limit}: {spent: number; limit: number}): string {
    return `This conversation: ${dollars(spent)} of ${dollars(limit)}`;
}

/** The send button of a conversation that may cost limitUSD: what is left of it. */
export function sendUpTo(limitUSD: number, cost: {spent: number; limit: number} | null): string {
    const left = cost ? Math.max(0, cost.limit - cost.spent) : Math.round(limitUSD * 100);
    return `Send · up to ${dollars(left)}`;
}
