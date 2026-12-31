/**
 * The event part of the Wails runtime, for tests. Like the real one, EventsOff
 * removes every listener of a name, and the function returned by EventsOn only
 * its own. A plain mock hides the difference.
 */
type Handler = (data?: unknown) => void;

const listeners = new Map<string, Set<{ handler: Handler }>>();

export function EventsOn(name: string, handler: Handler): () => void {
    const listener = { handler };
    const named = listeners.get(name) ?? new Set();
    listeners.set(name, named.add(listener));
    return () => { listeners.get(name)?.delete(listener); };
}

export function EventsOff(...names: string[]): void {
    names.forEach(name => listeners.delete(name));
}

/** Delivers an event of the backend to everyone who listens for it. */
export function emit(name: string, data?: unknown): void {
    [...listeners.get(name) ?? []].forEach(listener => listener.handler(data));
}

/** Forgets all listeners, between two tests. */
export function reset(): void {
    listeners.clear();
}

export function ClipboardSetText(): Promise<boolean> {
    return Promise.resolve(true);
}

export function BrowserOpenURL(): void {}

let dropped: ((x: number, y: number, paths: string[]) => void) | null = null;

export function OnFileDrop(callback: (x: number, y: number, paths: string[]) => void): void {
    dropped = callback;
}

export function OnFileDropOff(): void {
    dropped = null;
}

/** Drops files on the window, as the system does. */
export function drop(paths: string[]): void {
    dropped?.(0, 0, paths);
}
