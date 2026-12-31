import { useCallback, useEffect, useRef, useState } from 'react';
import { GetAppConfig, SetSetting } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import type { ConfigKey } from './settings';

const SAVED_MS = 2000;

/** What a row shows after a change. */
export type SaveState = { kind: 'saved' } | { kind: 'failed'; message: string };

export const messageOf = (error: unknown) => error instanceof Error ? error.message : String(error);

/** Shows "Saved" for a moment, or why saving failed until the next try, by the id of a row. */
export function useSaveStates() {
    const [states, setStates] = useState<Record<string, SaveState | undefined>>({});
    const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
    // Only the newest change of a row says how it went.
    const newest = useRef(new Map<string, number>());
    useEffect(() => {
        const running = timers.current;
        return () => running.forEach(clearTimeout);
    }, []);

    const set = useCallback((id: string, state: SaveState | undefined) =>
        setStates(previous => ({ ...previous, [id]: state })), []);

    /** Runs a change and says how it went. Returns false if it failed. */
    const report = useCallback(async (id: string, change: () => Promise<unknown>) => {
        clearTimeout(timers.current.get(id));
        set(id, undefined);
        const mine = (newest.current.get(id) ?? 0) + 1;
        newest.current.set(id, mine);
        const overtaken = () => newest.current.get(id) !== mine;
        try {
            await change();
        } catch (e) {
            console.error(`[settings] failed to save ${id}:`, e);
            if (!overtaken()) set(id, { kind: 'failed', message: messageOf(e) });
            return false;
        }
        if (overtaken()) return true;
        set(id, { kind: 'saved' });
        timers.current.set(id, setTimeout(() => set(id, undefined), SAVED_MS));
        return true;
    }, [set]);

    return { states, report };
}

/**
 * The settings of the backend. A change shows at once and is saved at once; the value
 * is then read back, so that one that failed or was limited shows what is in force.
 */
export function useSettings(report: (id: string, change: () => Promise<unknown>) => Promise<boolean>) {
    const [config, setConfig] = useState<app.AppConfig | null>(null);
    const [problem, setProblem] = useState<string | null>(null);

    // An answer that was asked for before the newest change would undo it on screen.
    const asked = useRef(0);
    const reload = useCallback(() => {
        const mine = ++asked.current;
        return GetAppConfig().then(found => { if (mine === asked.current) setConfig(found); }).catch(e => {
            console.error('[settings] failed to load the settings:', e);
            setProblem(messageOf(e));
        });
    }, []);
    useEffect(() => { void reload(); }, [reload]);

    const save = useCallback(async (key: ConfigKey, value: string | number | boolean) => {
        asked.current++;
        setConfig(previous => previous && app.AppConfig.createFrom({ ...previous, [key]: value }));
        await report(key, () => SetSetting(key, String(value)));
        await reload();
    }, [report, reload]);

    return { config, problem, save, reload };
}
