import { useRef, useState } from 'react';
import { ImportFromDevice, MirrorCloudAlbum } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { useToast } from '../ui/Toast/useToast';

/** What came of a download from the cloud. */
export interface CloudResult {
    albumTitle: string;
    path: string;
    succeeded: number;
    failed: number;
    total: number;
    errors: Array<{ filename: string; reason: string }>;
}

/** What Activity offers for the newest import and the newest download. */
export interface ImportsAction {
    label: string;
    onClick: () => void;
}

interface Notice {
    title: string;
    detail?: string;
    kind: 'info' | 'success' | 'error';
    action?: ImportsAction;
}

const photos = (count: number) => `${count} ${count === 1 ? 'photo' : 'photos'}`;
const KEEP = 'Do not delete photos from the device until an import has finished.';
const PERMISSION = 'CullSnap needs permission to control Photos. Turn it on in System Settings, ' +
    'Privacy & Security, Automation, then download the album again.';

/**
 * Starts imports and downloads and says what came of them. It lives with the main
 * screen, not with the sheet that starts them: the sheet closes at once.
 */
export function useImports(openDir: (dir: string) => void) {
    const [importing, setImporting] = useState(false);
    const [downloading, setDownloading] = useState(false);
    const [notice, setNotice] = useState<Notice | null>(null);
    const [deviceFolder, setDeviceFolder] = useState('');
    const [cloudResult, setCloudResult] = useState<CloudResult | null>(null);
    const [shownResult, setShownResult] = useState<CloudResult | null>(null);
    // Whether an event has already said why the running import ended.
    const reported = useRef(false);

    const open = (path: string): ImportsAction => ({ label: 'Open', onClick: () => { setNotice(null); openDir(path); } });
    const endImport = (next: Notice, path: string) => {
        reported.current = true;
        setImporting(false);
        setDeviceFolder(path);
        setNotice(path ? { ...next, action: open(path) } : next);
    };

    useBackendEvent('device-import-complete', (data: any) => {
        const count = data?.count || 0;
        endImport({ title: `${count} ${count === 1 ? 'file' : 'files'} imported`, kind: 'success' }, data?.path || '');
    });
    useBackendEvent('device-import-cancelled', (data: any) => {
        const count = data?.count || 0;
        const saved = count === 0
            ? 'No photos were saved.'
            : `${photos(count)} from this device ${count === 1 ? 'is' : 'are'} saved.`;
        endImport({ title: 'Import cancelled', detail: `${saved} ${KEEP}`, kind: 'info' }, count > 0 ? data?.path || '' : '');
    });
    useBackendEvent('device-import-error', (data: any) => {
        const count = data?.count || 0;
        const saved = count > 0 ? ` ${photos(count)} from this device ${count === 1 ? 'is' : 'are'} saved.` : '';
        endImport(
            { title: 'Import failed', detail: `${data?.error || 'The import stopped.'}${saved} ${KEEP}`, kind: 'error' },
            count > 0 ? data?.path || '' : '',
        );
    });

    useBackendEvent('cloud-download-result', (data: any) => {
        const result: CloudResult = { ...data, errors: data?.errors || [] };
        setDownloading(false);
        setCloudResult(result);
        const from = `from “${result.albumTitle}”`;
        if (result.failed === 0) {
            setNotice({
                title: `Downloaded ${photos(result.succeeded)} ${from}`, kind: 'success',
                action: result.path ? open(result.path) : undefined,
            });
        } else {
            setNotice({
                title: `${result.failed} of ${photos(result.total)} ${from} not downloaded`, kind: 'error',
                action: { label: 'Show what failed', onClick: () => { setNotice(null); setShownResult(result); } },
            });
        }
    });

    const startImport = (serial: string) => {
        if (importing) return;
        reported.current = false;
        setImporting(true);
        setDeviceFolder('');
        setNotice(null);
        ImportFromDevice(serial).catch((e: unknown) => {
            console.error('[add] the import failed:', e);
            if (reported.current) return;
            setImporting(false);
            setNotice({ title: 'Import failed', detail: String(e), kind: 'error' });
        });
    };

    const startDownload = (providerID: string, albumID: string, albumTitle: string) => {
        if (downloading) return;
        setDownloading(true);
        setCloudResult(null);
        setNotice(null);
        MirrorCloudAlbum(providerID, albumID, albumTitle)
            .catch((e: unknown) => {
                const why = String(e);
                console.error('[add] the download failed:', e);
                if (why.includes('context canceled')) {
                    setNotice({ title: 'Download stopped', kind: 'info' });
                } else {
                    const detail = why.includes('PERMISSION_DENIED:') ? PERMISSION : why;
                    setNotice({ title: `Could not download “${albumTitle}”`, detail, kind: 'error' });
                }
            })
            .finally(() => setDownloading(false));
    };

    useToast(notice && { ...notice, duration: notice.action ? 0 : undefined }, () => setNotice(null));

    const deviceAction = deviceFolder ? { label: 'Open', onClick: () => openDir(deviceFolder) } : undefined;
    const cloudAction = !cloudResult ? undefined
        : cloudResult.failed > 0 ? { label: 'Show what failed', onClick: () => setShownResult(cloudResult) }
            : cloudResult.path ? { label: 'Open', onClick: () => openDir(cloudResult.path) } : undefined;

    return {
        importing, downloading, startImport, startDownload, deviceAction, cloudAction,
        shownResult, closeResult: () => setShownResult(null),
    };
}
