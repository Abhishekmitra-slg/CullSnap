import { useState } from 'react';
import { DownloadUpdate, RestartForUpdate } from '../../wailsjs/go/app/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { useBackendEvent } from '../hooks/useBackendEvent';
import type { ToastMessage } from '../ui/Toast/toast';
import { useToast } from '../ui/Toast/useToast';

const UPGRADE = 'brew update && brew upgrade --cask cullsnap';

const failed = (what: string) => (e: unknown) => console.error(`[update] failed to ${what}:`, e);

/** Says that a new version is there, and offers the next step. */
export function UpdateToast() {
    const [message, setMessage] = useState<ToastMessage | null>(null);

    useBackendEvent('update:available', (data: { version: string; homebrew: boolean }) => {
        setMessage(data.homebrew ? {
            title: `Update ${data.version} is available through Homebrew`,
            detail: UPGRADE,
            duration: 0,
            action: {
                label: 'Copy command',
                onClick: () => { Promise.resolve(ClipboardSetText(UPGRADE)).catch(failed('copy the command')); },
            },
        } : {
            title: 'Update available',
            detail: `Version ${data.version} is ready to download.`,
            duration: 0,
            action: { label: 'Download & Install', onClick: () => { DownloadUpdate().catch(failed('download')); } },
        });
    });
    useBackendEvent('update:downloading', (data: { version: string }) => setMessage(
        { title: 'Downloading update', detail: `Downloading version ${data.version}…`, duration: 0 }));
    useBackendEvent('update:ready', () => setMessage({
        title: 'Update ready',
        detail: 'Restart to use the new version.',
        duration: 0,
        action: { label: 'Restart Now', onClick: () => { RestartForUpdate().catch(failed('restart')); } },
    }));
    useBackendEvent('update:error', (data: { message: string }) => setMessage(
        { title: 'Update failed', detail: data.message, kind: 'error' }));

    useToast(message, () => setMessage(null));
    return null;
}
