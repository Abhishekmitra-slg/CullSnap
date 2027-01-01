import {useCallback, useEffect, useRef, useState} from 'react';
import {GetAIProviders} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {reportError} from '../errorLog';
import {useBackendEvent} from '../hooks/useBackendEvent';
import {messageOf} from '../settings/useSettings';

/** The providers of the backend, null until they are read. reload reads again after a change. */
export function useProviders(version: number) {
    const [data, setData] = useState<app.AIProviders | null>(null);
    const [problem, setProblem] = useState<string | null>(null);
    // An answer that was asked for before the newest one would undo it on screen.
    const asked = useRef(0);
    const reload = useCallback(async () => {
        const mine = ++asked.current;
        try {
            const found = await GetAIProviders();
            if (mine !== asked.current) return;
            setData(found ?? null);
            setProblem(null);
        } catch (e) {
            if (mine !== asked.current) return;
            reportError('cloudai: providers', e);
            setProblem(messageOf(e));
        }
    }, []);
    useEffect(() => { void reload(); }, [reload, version]);
    // A run changes what was spent.
    useBackendEvent('ai:step-completed', () => { void reload(); });
    return {data, problem, reload};
}

export type Providers = ReturnType<typeof useProviders>;
