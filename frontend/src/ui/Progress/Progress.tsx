import {useSyncExternalStore} from 'react';
import {Progress as Base} from '@base-ui/react/progress';
import styles from './Progress.module.css';

const subscribe = (changed: () => void) => {
    document.addEventListener('visibilitychange', changed);
    return () => document.removeEventListener('visibilitychange', changed);
};

interface ProgressProps {
    /** What is being done. */
    label: string;
    /** Left out while the length is not known. */
    value?: number;
    max?: number;
    /** Violet, which marks the work of the AI and nothing else. */
    ai?: boolean;
}

/** How far some work is. */
export function Progress({label, value, max = 100, ai = false}: ProgressProps) {
    // A moving bar in a hidden window makes the web view draw for nobody.
    const visible = useSyncExternalStore(subscribe, () => document.visibilityState === 'visible');
    const unknown = value === undefined;
    return (
        <Base.Root className={ai ? `${styles.progress} ${styles.ai}` : styles.progress} value={unknown ? null : value} max={max}>
            <Base.Label className={styles.label}>{label}</Base.Label>
            <Base.Track className={styles.track}>
                <Base.Indicator className={unknown ? `${styles.unknown} ${visible ? styles.moving : ''}` : styles.indicator} />
            </Base.Track>
        </Base.Root>
    );
}
