import { modelStateText } from '../aiWords';
import styles from './SystemStatus.module.css';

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

/** The state of the description engine, in the status line. */
export function SystemStatus({ vlmStatus, onVLMClick }: { vlmStatus: VLMStatus | null; onVLMClick: () => void }) {
    if (!vlmStatus || vlmStatus.state === 'off') return null;

    return (
        <button
            type="button"
            onClick={onVLMClick}
            title={vlmStatus.modelName ? `${vlmStatus.modelName} (${vlmStatus.backend})` : undefined}
            className={styles.engine}
            style={{ color: vlmColor(vlmStatus.state) }}
        >
            Description model: {modelStateText(vlmStatus.state, !!vlmStatus.modelName).toLowerCase()}
        </button>
    );
}
