import { useCallback, useEffect, useState } from 'react';
import { GetAppConfig, ShouldShowWhatsNew } from '../../wailsjs/go/app/App';
import { useBackendEvent } from './useBackendEvent';

/**
 * Loads what the screen needs to know about the computer, and calls
 * showWhatsNew after an update. showWhatsNew must not change.
 */
export function useStartup(showWhatsNew: () => void): { probe: { OS: string } | undefined } {
    const [probe, setProbe] = useState<{ OS: string } | undefined>(undefined);

    const load = useCallback(() => {
        GetAppConfig().then(cfg => {
            if (cfg?.probe) setProbe(cfg.probe);
        }).catch(e => console.error('[startup] failed to load the config:', e));
    }, []);

    // The backend may still be starting, so load again once it reports ready.
    useBackendEvent('app-ready', load);
    useEffect(() => {
        load();
        ShouldShowWhatsNew().then(show => {
            if (show) showWhatsNew();
        }).catch(e => console.error('[startup] failed to ask for the news:', e));
    }, [load, showWhatsNew]);

    return { probe };
}
