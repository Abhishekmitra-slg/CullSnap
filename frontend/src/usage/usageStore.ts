// What AI has used, kept outside React state like the jobs: it changes during a
// run, and only what shows it may render.
import {useSyncExternalStore} from 'react';
import {GetAIUsage} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {EventsOn} from '../../wailsjs/runtime/runtime';
import {reportError} from '../errorLog';
import {toast} from '../ui/Toast/toast';
import {crossed} from './summary';

/** While a run goes on, the figures change no faster than this. */
export const HOLD_MS = 2_000;

let state: app.AIUsage | null = null;
const listeners = new Set<() => void>();
let stopListening: (() => void) | null = null;
let shownAt = 0;
let waiting: ReturnType<typeof setTimeout> | undefined;

function publish(next: app.AIUsage) {
    clearTimeout(waiting);
    waiting = undefined;
    shownAt = Date.now();
    state = next;
    listeners.forEach(listener => listener());
}

// Says once, as it happens, that a budget is nearly or wholly used. The first
// counts say nothing: they are not news.
function warn(next: app.AIUsage) {
    if (!state) return;
    for (const {source, usedUp} of crossed(state, next)) {
        toast.show({
            title: usedUp ? 'Budget used up' : '80% of the budget used',
            detail: `${source}, this month`,
            about: `ai-budget-${source}`,
        });
    }
}

function receive(next: app.AIUsage) {
    warn(next);
    const wait = shownAt + HOLD_MS - Date.now();
    if (next.running && wait > 0) {
        clearTimeout(waiting);
        waiting = setTimeout(() => publish(next), wait);
        return;
    }
    publish(next);
}

/** Asks for the counts again: a changed budget sends no event. */
export async function reloadUsage(): Promise<void> {
    try {
        const usage = await GetAIUsage('');
        if (usage) publish(usage);
    } catch (e) {
        reportError('usage: counting', e);
    }
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    if (!stopListening) {
        stopListening = EventsOn('ai:usage', (usage: app.AIUsage) => receive(usage));
        void reloadUsage();
    }
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
            stopListening?.();
            stopListening = null;
        }
    };
}

/** This month's use, null until it is known. */
export function useUsage(): app.AIUsage | null {
    return useSyncExternalStore(subscribe, () => state);
}

/** Empties the store, between two tests. */
export function resetUsage(): void {
    stopListening?.();
    stopListening = null;
    listeners.clear();
    clearTimeout(waiting);
    waiting = undefined;
    shownAt = 0;
    state = null;
}
