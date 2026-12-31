import { Check, Upload, X } from 'lucide-react';
import styles from './Grid.module.css';

export interface CellMarksProps {
    picked: boolean;
    rejected: boolean;
    exported: boolean;
    /** The AI's overall score from 0 to 1. */
    score?: number;
    rawFormat?: string;
    /** Set for a video, in seconds. */
    duration?: number;
}

function length(seconds: number): string {
    return `${Math.floor(seconds / 60)}:${Math.floor(seconds % 60).toString().padStart(2, '0')}`;
}

/**
 * The quiet marks on a picture. They are only for the eyes: the cell's name says
 * the same to a screen reader.
 */
export function CellMarks({ picked, rejected, exported, score, rawFormat, duration }: CellMarksProps) {
    return (
        <span className={styles.marks} aria-hidden="true">
            {picked && <span className={`${styles.flag} ${styles.pick}`} data-mark="pick"><Check size={10} strokeWidth={3} /></span>}
            {rejected && <span className={`${styles.flag} ${styles.reject}`} data-mark="reject"><X size={10} strokeWidth={3} /></span>}
            {score !== undefined && <span className={styles.score} data-mark="score">{Math.round(score * 100)}</span>}
            <span className={styles.facts}>
                {rawFormat && <span className={styles.fact}>{rawFormat}</span>}
                {duration !== undefined && <span className={styles.fact}>{length(duration)}</span>}
                {exported && <span className={styles.fact} data-mark="exported"><Upload size={10} strokeWidth={1.5} /></span>}
            </span>
        </span>
    );
}
