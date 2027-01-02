// The conversation, kept outside React state like the jobs: text arrives many
// times a second and must not draw the grid or the photo. It lives until the app
// closes and is stored nowhere (design-agents.md, 12).
import {useSyncExternalStore} from 'react';
import {EventsOn} from '../../wailsjs/runtime/runtime';
import type {Cost, Item, LimitEvent, ProposalEvent, RequestEvent, ShowEvent, Snapshot, StateEvent, StepEvent, Subject, TextEvent, Usage} from './types';

/** Arriving text is shown no more often than this. */
export const HOLD_MS = 50;
/** The most characters kept of one answer, and the most entries kept. A program
 * that floods must not fill the window's memory. */
export const MAX_TEXT = 200_000;
export const MAX_ITEMS = 1_000;

const empty: Snapshot = {subject: null, state: 'off', reason: '', items: [], usage: null, cost: null, clipped: false, direct: false};

let shown: Snapshot = empty;
let next: Snapshot = empty;
let waiting: ReturnType<typeof setTimeout> | undefined;
let keys = 0;
const listeners = new Set<() => void>();

function publish() {
    clearTimeout(waiting);
    waiting = undefined;
    if (shown === next) return;
    shown = next;
    listeners.forEach(listener => listener());
}

// Text is gathered for a moment; everything else shows at once.
function change(update: Partial<Snapshot>, hold = false) {
    next = {...next, ...update};
    if (!hold) publish();
    else waiting ??= setTimeout(publish, HOLD_MS);
}

function append(item: Item, hold = false) {
    const items = [...next.items, item];
    const dropped = items.length > MAX_ITEMS;
    change({items: dropped ? items.slice(-MAX_ITEMS) : items, clipped: next.clipped || dropped}, hold);
}

function replace(index: number, item: Item, hold = false) {
    const items = next.items.slice();
    items[index] = item;
    change({items}, hold);
}

// Searched from the end: what changes is nearly always among the latest.
function find(match: (item: Item) => boolean): number {
    for (let i = next.items.length - 1; i >= 0; i--) {
        if (match(next.items[i])) return i;
    }
    return -1;
}

const newKey = () => `i${++keys}`;

/** What the person sent. The window calls it as it hands the prompt to the backend. */
export function addPrompt(text: string): void {
    append({kind: 'prompt', key: newKey(), text});
}

export function receiveState({state, reason}: StateEvent): void {
    // Work goes on after a limit of money only once it was raised.
    const last = next.items[next.items.length - 1];
    if (state === 'working' && last?.kind === 'limit' && last.limit.what === 'budget') {
        replace(next.items.length - 1, {...last, passed: true});
    }
    change({state, reason: reason ?? ''});
}

export function receiveText({turn, text}: TextEvent): void {
    // Only the last entry grows: text after a step starts a new paragraph below it.
    const index = next.items.length - 1;
    const last = next.items[index];
    if (last?.kind === 'text' && last.turn === turn) {
        if (last.text.length >= MAX_TEXT) return;
        replace(index, {...last, text: (last.text + text).slice(0, MAX_TEXT)}, true);
        return;
    }
    append({kind: 'text', key: newKey(), turn, text: text.slice(0, MAX_TEXT)}, true);
}

export function receiveStep(step: StepEvent): void {
    const index = find(item => item.kind === 'steps' && item.turn === step.turn && item.steps.some(s => s.id === step.id));
    const found = next.items[index];
    if (found?.kind === 'steps') {
        replace(index, {...found, steps: found.steps.map(s => (s.id === step.id ? step : s))});
        return;
    }
    const last = next.items[next.items.length - 1];
    if (last?.kind === 'steps' && last.turn === step.turn) {
        replace(next.items.length - 1, {...last, steps: [...last.steps, step]});
        return;
    }
    append({kind: 'steps', key: newKey(), turn: step.turn, steps: [step]});
}

export function receiveProposal(proposal: ProposalEvent): void {
    const index = find(item => item.kind === 'proposal' && item.proposal.run === proposal.run);
    const found = next.items[index];
    if (found) replace(index, {kind: 'proposal', key: found.key, proposal});
    else append({kind: 'proposal', key: newKey(), proposal});
}

/** The requests of one turn stand as one block. */
export function receiveRequest(request: RequestEvent): void {
    const index = find(item => item.kind === 'requests' && item.turn === request.turn);
    const found = next.items[index];
    if (found?.kind !== 'requests') {
        append({kind: 'requests', key: newKey(), turn: request.turn, requests: [request]});
        return;
    }
    const known = found.requests.some(r => r.id === request.id);
    const requests = known ? found.requests.map(r => (r.id === request.id ? request : r)) : [...found.requests, request];
    replace(index, {...found, requests});
}

export function receiveLimit(limit: LimitEvent): void {
    append({kind: 'limit', key: newKey(), limit});
}

/** A later offer of the same turn takes the place of the earlier one. */
export function receiveShow({turn, files}: ShowEvent): void {
    const index = find(item => item.kind === 'show' && item.turn === turn);
    const found = next.items[index];
    if (found) replace(index, {kind: 'show', key: found.key, turn, files});
    else append({kind: 'show', key: newKey(), turn, files});
}

export function receiveCost(cost: Cost): void {
    change({cost});
}

/** The switch "let it mark photos itself", as the backend took it. */
export function setDirect(direct: boolean): void {
    change({direct});
}

export function receiveUsage(usage: Usage): void {
    change({usage});
}

/** Starts over: a new conversation, about what it now is. */
export function clearConversation(subject: Subject | null = null): void {
    next = {...empty, state: next.state === 'ended' ? 'off' : next.state, subject};
    publish();
}

/**
 * Takes in the backend's events. The app calls it once at its start, not the
 * tab, so that nothing is lost while the tab is closed. Returns what stops it.
 */
export function listenToAssistant(): () => void {
    const stops = [
        EventsOn('agent:state', receiveState),
        EventsOn('agent:text', receiveText),
        EventsOn('agent:step', receiveStep),
        EventsOn('agent:proposal', receiveProposal),
        EventsOn('agent:request', receiveRequest),
        EventsOn('agent:limit', receiveLimit),
        EventsOn('agent:show', receiveShow),
        EventsOn('agent:usage', receiveUsage),
        EventsOn('agent:cost', receiveCost),
    ];
    return () => stops.forEach(stop => stop());
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

export function useConversation(): Snapshot {
    return useSyncExternalStore(subscribe, () => shown);
}

/** The id of the assistant while it may mark photos by itself and a turn runs. */
export function useMarking(): string | null {
    return useSyncExternalStore(subscribe, () => (shown.direct && shown.state === 'working' ? shown.subject?.agent ?? null : null));
}

/** The state alone, for a dot or a status line that must not follow the text. */
export function useSessionState() {
    return useSyncExternalStore(subscribe, () => shown.state);
}

/** For tests: forgets everything, waiting text included. */
export function resetAssistant(): void {
    clearTimeout(waiting);
    waiting = undefined;
    keys = 0;
    shown = next = empty;
    listeners.forEach(listener => listener());
}
