import { useState } from 'react';
import { useBackendEvent } from '../hooks/useBackendEvent';

interface SysMetrics {
    cpu: number;
    ram: number;
    diskRead: number;
    diskWrite: number;
    netSent: number;
    netRecv: number;
}

interface VLMStatus {
    state: string;
    modelName: string;
    backend: string;
}

function vlmColor(state: string): string {
    switch (state) {
    case 'ready':
        return 'var(--color-text-2)';
    case 'starting':
    case 'busy':
        return 'var(--color-star)';
    case 'error':
    case 'crashed':
        return 'var(--color-reject)';
    default:
        return 'var(--color-text-3)';
    }
}

/** The load on the computer and the state of the description engine, in the status line. */
export function SystemStatus({ vlmStatus, onVLMClick }: { vlmStatus: VLMStatus | null; onVLMClick: () => void }) {
    // Listened to here, so that the figures don't redraw the whole window as they arrive.
    const [metrics, setMetrics] = useState<SysMetrics | null>(null);
    useBackendEvent('sys-metrics', setMetrics);

    return (
        <>
            {metrics && (
                <div className="sys-metrics flex items-center gap-3" style={{ background: 'transparent', border: 'none', boxShadow: 'none' }}>
                    <span title="CPU Usage">CPU: {metrics.cpu.toFixed(1)}%</span>
                    <span title="Backend Engine Memory Usage">Engine RAM: {metrics.ram.toFixed(0)} MB</span>
                    <span title="Disk Read/Write">Disk: {(metrics.diskRead || 0).toFixed(1)}/{(metrics.diskWrite || 0).toFixed(1)} MB/s</span>
                    <span title="Network Send/Recv">Net: {(metrics.netSent || 0).toFixed(1)}/{(metrics.netRecv || 0).toFixed(1)} KB/s</span>
                </div>
            )}
            {vlmStatus && vlmStatus.state !== 'off' && (
                <button
                    type="button"
                    onClick={onVLMClick}
                    title={vlmStatus.modelName ? `${vlmStatus.modelName} (${vlmStatus.backend})` : undefined}
                    style={{ background: 'none', border: 'none', font: 'inherit', color: vlmColor(vlmStatus.state), cursor: 'pointer' }}
                >
                    AI: {vlmStatus.state}
                </button>
            )}
        </>
    );
}
