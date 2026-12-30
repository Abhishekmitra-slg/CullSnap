import { useState } from 'react';
import { useBackendEvent } from '../hooks/useBackendEvent';

/** Offers the import when a phone or camera is connected. */
export function DeviceToast({ onImport }: { onImport: () => void }) {
    const [device, setDevice] = useState<{ name: string; serial: string } | null>(null);

    useBackendEvent('device-connected', (data: any) => {
        console.log('[device] auto-detected:', data);
        setDevice({ name: data?.name || 'Device', serial: data?.serial || '' });
    });
    useBackendEvent('device-disconnected', () => setDevice(null));

    if (!device) return null;

    return (
        <div data-theme="dark" style={{
            position: 'fixed',
            bottom: 40,
            right: 20,
            zIndex: 10000,
            background: 'rgba(30, 30, 40, 0.95)',
            backdropFilter: 'blur(12px)',
            border: '1px solid rgba(129, 140, 248, 0.3)',
            borderRadius: 12,
            padding: '12px 16px',
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            boxShadow: '0 8px 32px rgba(0,0,0,0.4)',
            maxWidth: 360,
        }}>
            <div style={{
                width: 36, height: 36, borderRadius: '50%',
                background: 'rgba(129, 140, 248, 0.15)',
                display: 'flex', alignItems: 'center', justifyContent: 'center',
                flexShrink: 0,
            }}>
                <span style={{ fontSize: '1.1rem' }}>&#128241;</span>
            </div>
            <div style={{ flex: 1 }}>
                <div style={{ fontWeight: 600, fontSize: '0.85rem', color: 'var(--text-primary, #fff)' }}>
                    {device.name} connected
                </div>
                <div style={{ fontSize: '0.72rem', color: 'var(--text-secondary, #aaa)', marginTop: 2 }}>
                    Import photos directly to CullSnap
                </div>
            </div>
            <div style={{ display: 'flex', gap: 6, flexShrink: 0 }}>
                <button
                    className="btn btn-gradient"
                    style={{ fontSize: '0.72rem', padding: '4px 10px' }}
                    onClick={() => { setDevice(null); onImport(); }}
                >
                    Import
                </button>
                <button
                    className="btn"
                    style={{ fontSize: '0.72rem', padding: '4px 8px' }}
                    onClick={() => setDevice(null)}
                >
                    Dismiss
                </button>
            </div>
        </div>
    );
}
