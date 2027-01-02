// The requests of connected programs that wait for the person. Activity, the
// status line, the inspector button and one toast all show them, so they are
// kept once, outside React state.
import {useSyncExternalStore} from 'react';
import {GetAgentRequests} from '../../wailsjs/go/app/App';
import {EventsOn} from '../../wailsjs/runtime/runtime';
import type {RequestEvent} from '../assistant/types';

// A request runs out with time alone, which nothing tells the window about.
const LOOK_AGAIN_MS = 60_000;

const NONE: readonly RequestEvent[] = [];
let requests = NONE;
const listeners = new Set<() => void>();
let stop: (() => void) | null = null;

function publish(next: readonly RequestEvent[]) {
    // Looking again must not draw everything again when nothing changed.
    if (JSON.stringify(next) === JSON.stringify(requests)) return;
    requests = next;
    listeners.forEach(listener => listener());
}

function read() {
    // Refused while connecting is switched off, and then nothing waits.
    Promise.resolve(GetAgentRequests())
        // An assistant's request has its card in the conversation.
        .then(all => publish(Array.isArray(all) ? (all as RequestEvent[]).filter(r => r.from) : NONE))
        .catch(() => publish(NONE));
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    if (!stop) {
        const off = EventsOn('requests:changed', read);
        const timer = setInterval(read, LOOK_AGAIN_MS);
        stop = () => {
            off?.();
            clearInterval(timer);
        };
        read();
    }
    return () => {
        listeners.delete(listener);
        if (listeners.size === 0) {
            stop?.();
            stop = null;
        }
    };
}

/** What connected programs ask for, the oldest first. */
export function useProgramRequests(): readonly RequestEvent[] {
    return useSyncExternalStore(subscribe, () => requests);
}

/** For tests: forgets what was read. */
export function resetProgramRequests() {
    stop?.();
    stop = null;
    listeners.clear();
    requests = NONE;
}
