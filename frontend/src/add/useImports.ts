import { useRef, useState } from 'react';
import { ImportFromDevice, MirrorCloudAlbum } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { useToast } from '../ui/Toast/useToast';

/** What came of a download from the cloud. */
export interface CloudResult {
    provider: string;
    albumID: string;
    albumTitle: string;
    path: string;
    succeeded: number;
    /** Photos that an earlier download had already brought. */
    skipped: number;
    /** It was stopped before the end of the album. */
    stopped: boolean;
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
/** The photos of the album that are on this computer: new ones and earlier ones. */
export const photosHere = (result: CloudResult) => result.succeeded + result.skipped;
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
    // Each has a notice of its own: the end of a download must not take away
    // the warning that a failed import leaves.
    const [importNotice, setImportNotice] = useState<Notice | null>(null);
    const [downloadNotice, setDownloadNotice] = useState<Notice | null>(null);
    const [deviceFolder, setDeviceFolder] = useState('');
    const [cloudResult, setCloudResult] = useState<CloudResult | null>(null);
    const [shownResult, setShownResult] = useState<CloudResult | null>(null);
    // Whether an event has already said why the running import ended.
    const reported = useRef(false);

    const open = (path: string, dismiss: (none: null) => void): ImportsAction =>
        ({ label: 'Open', onClick: () => { dismiss(null); openDir(path); } });
    const endImport = (next: Notice, path: string) => {
        reported.current = true;
        setImporting(false);
        setDeviceFolder(path);
        setImportNotice(path ? { ...next, action: open(path, setImportNotice) } : next);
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
        const here = photosHere(result);
        const action = here > 0 && result.path ? open(result.path, setDownloadNotice) : undefined;
        if (result.stopped) {
            const detail = here === 0 ? 'No photos were saved.' : `${photos(here)} ${from} ${here === 1 ? 'is' : 'are'} here.`;
            setDownloadNotice({ title: 'Download stopped', detail, kind: 'info', action });
        } else if (result.failed === 0) {
            setDownloadNotice({ title: `Downloaded ${photos(here)} ${from}`, kind: 'success', action });
        } else {
            setDownloadNotice({
                title: `${result.failed} of ${photos(result.total)} ${from} not downloaded`, kind: 'error',
                action: { label: 'Show what failed', onClick: () => { setDownloadNotice(null); setShownResult(result); } },
            });
        }
    });

    const startImport = (serial: string) => {
        if (importing) return;
        reported.current = false;
        setImporting(true);
        setDeviceFolder('');
        setImportNotice(null);
        ImportFromDevice(serial).catch((e: unknown) => {
            console.error('[add] the import failed:', e);
            if (reported.current) return;
            setImporting(false);
            setImportNotice({ title: 'Import failed', detail: String(e), kind: 'error' });
        });
    };

    const startDownload = (providerID: string, albumID: string, albumTitle: string) => {
        if (downloading) return;
        setDownloading(true);
        setCloudResult(null);
        setDownloadNotice(null);
        MirrorCloudAlbum(providerID, albumID, albumTitle)
            .catch((e: unknown) => {
                const why = String(e);
                console.error('[add] the download failed:', e);
                if (why.includes('context canceled')) {
                    setDownloadNotice({ title: 'Download stopped', kind: 'info' });
                } else {
                    const detail = why.includes('PERMISSION_DENIED:') ? PERMISSION : why;
                    const again = { label: 'Try again', onClick: () => startDownload(providerID, albumID, albumTitle) };
                    setDownloadNotice({ title: `Could not download “${albumTitle}”`, detail, kind: 'error', action: again });
                }
            })
            .finally(() => setDownloading(false));
    };

    // A notice with a button waits to be answered.
    const stays = (notice: Notice | null) => notice && { ...notice, duration: notice.action ? 0 : undefined };
    useToast(stays(importNotice), () => setImportNotice(null));
    useToast(stays(downloadNotice), () => setDownloadNotice(null));

    const deviceAction = deviceFolder ? { label: 'Open', onClick: () => openDir(deviceFolder) } : undefined;
    const cloudAction = !cloudResult ? undefined
        : cloudResult.failed > 0 && !cloudResult.stopped ? { label: 'Show what failed', onClick: () => setShownResult(cloudResult) }
            : cloudResult.path && photosHere(cloudResult) > 0 ? { label: 'Open', onClick: () => openDir(cloudResult.path) } : undefined;

    return {
        importing, downloading, startImport, startDownload, deviceAction, cloudAction,
        /** Downloads the album again: what is already here is not fetched twice. */
        retry: (result: CloudResult) => {
            setShownResult(null);
            startDownload(result.provider, result.albumID, result.albumTitle);
        },
        shownResult, closeResult: () => setShownResult(null),
    };
}
