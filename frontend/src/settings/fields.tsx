import { useState } from 'react';
import styles from './settings.module.css';

/** The names that a control gets from its row. */
export interface Labels {
    'aria-labelledby': string;
    'aria-describedby': string | undefined;
}

export function Switch({ checked, onChange, labels, disabled }: { checked: boolean; onChange: (checked: boolean) => void; labels: Labels; disabled?: boolean }) {
    return <input {...labels} className={styles.switch} type="checkbox" checked={checked} disabled={disabled} onChange={e => onChange(e.target.checked)} />;
}

interface SliderProps {
    value: number;
    min: number;
    max: number;
    step?: number;
    /** The value as shown beside the slider. */
    format?: (value: number) => string;
    onCommit: (value: number) => void;
    labels: Labels | { 'aria-label': string };
}

/** A slider that saves when it is let go, not while it moves. */
export function Slider({ value, min, max, step = 1, format = String, onCommit, labels }: SliderProps) {
    const [draft, setDraft] = useState<number | null>(null);
    const shown = draft ?? value;
    const commit = () => {
        if (draft !== null && draft !== value) onCommit(draft);
        setDraft(null);
    };
    return (
        <span className={styles.slider}>
            <input {...labels} type="range" min={min} max={Math.max(max, value)} step={step} value={shown}
                onChange={e => setDraft(Number(e.target.value))} onPointerUp={commit} onKeyUp={commit} onBlur={commit} />
            <span className={styles.figure}>{format(shown)}</span>
        </span>
    );
}

export function formatBytes(bytes: number): string {
    if (!bytes) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const unit = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    return `${(bytes / 1024 ** unit).toFixed(unit ? 1 : 0)} ${units[unit]}`;
}
