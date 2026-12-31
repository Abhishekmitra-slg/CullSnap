import { useState } from 'react';
import { X, Download, RotateCcw, AlertTriangle, Loader } from 'lucide-react';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { DownloadUpdate, RestartForUpdate } from '../../wailsjs/go/app/App';

type ToastState =
    | { kind: 'available'; version: string; releaseURL: string; homebrew: boolean }
    | { kind: 'downloading'; version: string }
    | { kind: 'ready' }
    | { kind: 'error'; message: string }
    | null;

export function UpdateToast() {
    const [toast, setToast] = useState<ToastState>(null);
    const [dismissed, setDismissed] = useState(false);

    const show = (next: ToastState) => {
        setToast(next);
        setDismissed(false);
    };
    useBackendEvent('update:available', (data: { version: string; releaseURL: string; homebrew: boolean }) => {
        show({ kind: 'available', version: data.version, releaseURL: data.releaseURL, homebrew: data.homebrew });
    });
    useBackendEvent('update:downloading', (data: { version: string }) => show({ kind: 'downloading', version: data.version }));
    useBackendEvent('update:ready', () => show({ kind: 'ready' }));
    useBackendEvent('update:error', (data: { message: string }) => show({ kind: 'error', message: data.message }));

    if (!toast || dismissed) return null;

    const borderColor =
        toast.kind === 'error' ? 'var(--color-reject)' :
        toast.kind === 'downloading' ? 'var(--color-primary)' :
        'var(--color-text-2)';

    return (
        <div
            style={{
                position: 'fixed',
                bottom: 40,
                right: 16,
                zIndex: 'var(--layer-panel)',
                background: 'var(--color-raised)',
                border: `1px solid ${borderColor}`,
                borderRadius: 10,
                padding: '14px 16px',
                width: 300,
                boxShadow: 'var(--shadow-float)',
                color: 'var(--text-primary)',
            }}
        >
            <button
                onClick={() => setDismissed(true)}
                style={{
                    position: 'absolute',
                    top: 8,
                    right: 8,
                    background: 'none',
                    border: 'none',
                    cursor: 'pointer',
                    color: 'var(--text-secondary)',
                    display: 'flex',
                    alignItems: 'center',
                    padding: 2,
                }}
            >
                <X size={14} />
            </button>

            {toast.kind === 'available' && !toast.homebrew && (
                <>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <Download size={15} style={{ color: 'var(--color-text-2)' }} />
                        <span style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Update Available</span>
                    </div>
                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '0 0 12px' }}>
                        Version {toast.version} is ready to download.
                    </p>
                    <div style={{ display: 'flex', gap: 8 }}>
                        <button
                            className="btn btn-primary"
                            style={{ fontSize: 'var(--font-12)', padding: '5px 12px', flex: 1 }}
                            onClick={() => DownloadUpdate().catch(console.error)}
                        >
                            Download &amp; Install
                        </button>
                        <button
                            className="btn outline"
                            style={{ fontSize: 'var(--font-12)', padding: '5px 12px' }}
                            onClick={() => setDismissed(true)}
                        >
                            Later
                        </button>
                    </div>
                </>
            )}

            {toast.kind === 'available' && toast.homebrew && (
                <>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <Download size={15} style={{ color: 'var(--color-text-2)' }} />
                        <span style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Update Available</span>
                    </div>
                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '0 0 8px' }}>
                        Version {toast.version} is available via Homebrew.
                    </p>
                    <code style={{
                        display: 'block',
                        fontSize: 'var(--font-12)',
                        background: 'var(--color-hover)',
                        borderRadius: 5,
                        padding: '5px 8px',
                        color: 'var(--text-primary)',
                        marginBottom: 10,
                        userSelect: 'text',
                        WebkitUserSelect: 'text',
                    }}>
                        brew update &amp;&amp; brew upgrade --cask cullsnap
                    </code>
                    <button
                        className="btn outline"
                        style={{ fontSize: 'var(--font-12)', padding: '5px 12px' }}
                        onClick={() => setDismissed(true)}
                    >
                        Dismiss
                    </button>
                </>
            )}

            {toast.kind === 'downloading' && (
                <>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <Loader size={15} className="spin" style={{ color: 'var(--color-primary)' }} />
                        <span style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Downloading Update</span>
                    </div>
                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: 0 }}>
                        Downloading version {toast.version}…
                    </p>
                </>
            )}

            {toast.kind === 'ready' && (
                <>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <RotateCcw size={15} style={{ color: 'var(--color-text-2)' }} />
                        <span style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Update Ready</span>
                    </div>
                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '0 0 12px' }}>
                        Applied to disk. Restart to use the new version.
                    </p>
                    <div style={{ display: 'flex', gap: 8 }}>
                        <button
                            className="btn btn-primary"
                            style={{ fontSize: 'var(--font-12)', padding: '5px 12px', flex: 1 }}
                            onClick={() => RestartForUpdate().catch(console.error)}
                        >
                            Restart Now
                        </button>
                        <button
                            className="btn outline"
                            style={{ fontSize: 'var(--font-12)', padding: '5px 12px' }}
                            onClick={() => setDismissed(true)}
                        >
                            Later
                        </button>
                    </div>
                </>
            )}

            {toast.kind === 'error' && (
                <>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <AlertTriangle size={15} style={{ color: 'var(--color-reject)' }} />
                        <span style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Update Failed</span>
                    </div>
                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: 0 }}>
                        {toast.message}
                    </p>
                </>
            )}
        </div>
    );
}
