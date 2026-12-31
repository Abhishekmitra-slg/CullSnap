import { useState } from 'react';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { useToast } from '../ui/Toast/useToast';

/** Offers the import when a phone or camera is connected. */
export function DeviceToast({ onImport }: { onImport: () => void }) {
    const [device, setDevice] = useState<{ name: string; serial: string } | null>(null);
    const forget = () => setDevice(null);

    useBackendEvent('device-connected', (data: any) => {
        console.log('[device] auto-detected:', data);
        setDevice({ name: data?.name || 'Device', serial: data?.serial || '' });
    });
    useBackendEvent('device-disconnected', forget);

    useToast(device && {
        title: `${device.name} connected`,
        detail: 'Import photos directly to CullSnap',
        // An offer waits for an answer.
        duration: 0,
        action: { label: 'Import', onClick: () => { forget(); onImport(); } },
    }, forget);

    return null;
}
