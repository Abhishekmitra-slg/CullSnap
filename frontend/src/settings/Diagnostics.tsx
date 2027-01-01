import { useEffect, useState } from 'react';
import { WatchMetrics } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';
import styles from './settings.module.css';

interface SysMetrics {
    cpu: number;
    ram: number;
    diskRead: number;
    diskWrite: number;
    netSent: number;
    netRecv: number;
}

// The backend stops after ten seconds without this sign of life.
const STILL_LOOKING_MS = 4000;

const watch = (on: boolean) => {
    Promise.resolve(WatchMetrics(on)).catch(e => console.error('[diagnostics] failed to watch the system figures:', e));
};

/** The load on the computer. The backend only reads it while this is on screen. */
export function Diagnostics() {
    const [metrics, setMetrics] = useState<SysMetrics | null>(null);
    useBackendEvent('sys-metrics', setMetrics);

    useEffect(() => {
        watch(true);
        const timer = setInterval(() => watch(true), STILL_LOOKING_MS);
        return () => {
            clearInterval(timer);
            watch(false);
        };
    }, []);

    const figure = (value: number | undefined, unit: string) => `${(value || 0).toFixed(1)} ${unit}`;

    return (
        <div className={styles.facts}>
            <span>CPU</span><span>{metrics ? figure(metrics.cpu, '%') : '—'}</span>
            <span>Description model memory</span><span>{metrics ? figure(metrics.ram, 'MB') : '—'}</span>
            <span>Disk read / write</span>
            <span>{metrics ? `${(metrics.diskRead || 0).toFixed(1)} / ${figure(metrics.diskWrite, 'MB/s')}` : '—'}</span>
            <span>Network sent / received</span>
            <span>{metrics ? `${(metrics.netSent || 0).toFixed(1)} / ${figure(metrics.netRecv, 'KB/s')}` : '—'}</span>
        </div>
    );
}
