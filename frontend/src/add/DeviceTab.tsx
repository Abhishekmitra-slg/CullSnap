import { useCallback, useEffect, useState } from 'react';
import { Camera, HardDrive, RefreshCw, Smartphone } from 'lucide-react';
import { GetConnectedDevices, GetImportsStatus, OpenImageCapture } from '../../wailsjs/go/app/App';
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

// On a Mac, Image Capture copies the photos of these; CullSnap cannot.
const byImageCapture = (os: string, type: string) => os === 'darwin' && (type === 'iphone' || type === 'camera');

// What to do in Image Capture. The names are those of Apple's user guide.
function ImageCaptureSteps({ folder }: { folder: string }) {
    return (
        <div className={styles.note}>
            <p>CullSnap cannot copy these photos itself. Copy them with Image Capture:</p>
            <ol className={styles.steps}>
                <li>Unlock the device. If asked, tap “Trust This Computer”.</li>
                <li>Press “Open Image Capture” and select the device in its sidebar.</li>
                <li>Under “Import To” at the bottom, choose “Other” and pick {folder || 'a folder on this Mac'}.</li>
                <li>Click “Download All”, or select photos and click “Download”.</li>
                <li>When it has finished, choose the Folder tab here and open that folder.</li>
            </ol>
        </div>
    );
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
    const [captureProblem, setCaptureProblem] = useState('');
    const openCapture = (serial: string) => {
        setCaptureProblem('');
        OpenImageCapture(serial).catch(e => {
            console.error('[add] failed to open Image Capture:', e);
            setCaptureProblem(String(e));
        });
    };
    const capture = devices?.some(dev => byImageCapture(os, dev.type)) ?? false;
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
                                {byImageCapture(os, dev.type) ? (
                                    <Button size="small" kind="primary" onClick={() => openCapture(dev.serial)}>
                                        Open Image Capture
                                    </Button>
                                ) : (
                                    <Button size="small" kind="primary" disabled={importing} onClick={() => onImport(dev.serial)}>
                                        Import Photos
                                    </Button>
                                )}
                            </li>
                        );
                    })}
                </ul>
            )}
            {captureProblem && <p role="alert" className={styles.error}>{captureProblem}</p>}
            {capture && <ImageCaptureSteps folder={imports?.dir ?? ''} />}
            {importing && <p role="status" className={styles.note}>An import is running. Activity shows it.</p>}
            {!capture && (
                <p className={styles.note}>
                    <strong>By hand:</strong>{' '}
                    {os === 'darwin'
                        ? 'open Image Capture, select your device, drag the photos to a folder, then open that folder in CullSnap.'
                        : 'find the DCIM folder of your device in your file manager, copy the photos to a folder, then open that folder in CullSnap.'}
                </p>
            )}
        </div>
    );
}
