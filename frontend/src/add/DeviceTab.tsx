import { useCallback, useEffect, useState } from 'react';
import { Camera, HardDrive, RefreshCw, Smartphone } from 'lucide-react';
import { GetConnectedDevices, GetImportsStatus } from '../../wailsjs/go/app/App';
import type { app, device } from '../../wailsjs/go/models';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { LinuxSetup } from './LinuxSetup';
import styles from './add.module.css';

interface DeviceTabProps {
    os: string;
    /** An import is running, so no second one can start. */
    importing: boolean;
    onImport: (serial: string) => void;
}

const ICONS: Record<string, typeof Camera> = { camera: Camera, storage: HardDrive };

// The connected devices and the folder their photos go to.
function useDevices() {
    const [devices, setDevices] = useState<device.Device[] | null>(null);
    const [imports, setImports] = useState<app.ImportsStatus | null>(null);
    const [problem, setProblem] = useState('');

    const load = useCallback(() => {
        GetImportsStatus()
            .then(setImports)
            .catch(e => console.error('[add] failed to load the imports folder:', e));
        setProblem('');
        GetConnectedDevices()
            .then(list => setDevices(list || []))
            .catch(e => {
                console.error('[add] failed to load devices:', e);
                setProblem(`Failed to detect devices: ${e}`);
                setDevices([]);
            });
    }, []);
    useEffect(load, [load]);
    useBackendEvent('device-connected', load);
    useBackendEvent('device-disconnected', load);

    return { devices, imports, problem, load };
}

function HowToConnect({ os }: { os: string }) {
    return (
        <p className={styles.note}>
            No devices found. Connect your device by USB and unlock it. If asked, tap “Trust This Computer”.
            {os === 'linux' && ' For Android, choose “File Transfer” mode.'}
            {os === 'darwin' && ' For Android, choose the USB mode “Photo Transfer (PTP)”.'}
        </p>
    );
}

/** Importing from a camera or phone. */
export function DeviceTab({ os, importing, onImport }: DeviceTabProps) {
    const { devices, imports, problem, load } = useDevices();
    return (
        <div className={styles.tab}>
            {imports && (
                <div>
                    <p className={styles.note}>Photos are saved to {imports.dir}</p>
                    {imports.syncProvider && <p className={styles.warning}>This folder syncs to {imports.syncProvider}</p>}
                    {imports.problem && <p role="alert" className={styles.error}>{imports.problem}</p>}
                </div>
            )}
            {problem && <p role="alert" className={styles.error}>{problem}</p>}
            {os === 'linux' && <LinuxSetup />}
            <div className={styles.head}>
                <h3 className={styles.heading}>Connected devices</h3>
                <IconButton label="Look for devices again" icon={<RefreshCw size={14} />} onClick={load} />
            </div>
            {devices === null && <p className={styles.note}>Looking for devices…</p>}
            {devices?.length === 0 && <HowToConnect os={os} />}
            {devices && devices.length > 0 && (
                <ul className={styles.list}>
                    {devices.map(dev => {
                        const Icon = ICONS[dev.type] ?? Smartphone;
                        return (
                            <li key={dev.serial} className={styles.row}>
                                <Icon size={18} aria-hidden="true" />
                                <span className={styles.what}>
                                    <strong>{dev.name}</strong>
                                    <span className={styles.note}>{dev.serial.substring(0, 12)}{dev.serial.length > 12 ? '…' : ''}</span>
                                </span>
                                <Button size="small" kind="primary" disabled={importing} onClick={() => onImport(dev.serial)}>
                                    Import Photos
                                </Button>
                            </li>
                        );
                    })}
                </ul>
            )}
            {importing && <p role="status" className={styles.note}>An import is running. Activity shows it.</p>}
            <p className={styles.note}>
                <strong>By hand:</strong>{' '}
                {os === 'darwin'
                    ? 'open Image Capture, select your device, drag the photos to a folder, then open that folder in CullSnap.'
                    : 'find the DCIM folder of your device in your file manager, copy the photos to a folder, then open that folder in CullSnap.'}
            </p>
        </div>
    );
}
