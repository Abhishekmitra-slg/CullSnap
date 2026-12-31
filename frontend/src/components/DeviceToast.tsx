import { useState } from 'react';
import { Smartphone } from 'lucide-react';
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
        <div style={{
            position: 'fixed',
            bottom: 40,
            right: 20,
            zIndex: 'var(--layer-toast)',
            background: 'var(--color-raised)',
            backdropFilter: 'blur(12px)',
            border: '1px solid var(--color-line)',
            borderRadius: 12,
            padding: '12px 16px',
            display: 'flex',
            alignItems: 'center',
            gap: 12,
            boxShadow: 'var(--shadow-float)',
            maxWidth: 360,
        }}>
            <div style={{
                width: 36, height: 36, borderRadius: '50%',
                background: 'var(--color-hover)',
                display: 'flex', alignItems: 'center', justifyContent: 'center',
                flexShrink: 0,
            }}>
                <Smartphone size={16} strokeWidth={1.5} aria-hidden="true" />
            </div>
            <div style={{ flex: 1 }}>
                <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--color-text)' }}>
                    {device.name} connected
                </div>
                <div style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-2)', marginTop: 2 }}>
                    Import photos directly to CullSnap
                </div>
            </div>
            <div style={{ display: 'flex', gap: 6, flexShrink: 0 }}>
                <button
                    className="btn btn-gradient"
                    style={{ fontSize: 'var(--font-12)', padding: '4px 10px' }}
                    onClick={() => { setDevice(null); onImport(); }}
                >
                    Import
                </button>
                <button
                    className="btn"
                    style={{ fontSize: 'var(--font-12)', padding: '4px 8px' }}
                    onClick={() => setDevice(null)}
                >
                    Dismiss
                </button>
            </div>
        </div>
    );
}
