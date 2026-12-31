import { Star } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import styles from './SelectionBar.module.css';

export interface SelectionBarProps {
    count: number;
    /** Then the pick button takes the picks away. */
    allPicked: boolean;
    onPick: () => void;
    onRate: (stars: number) => void;
    onClearRating: () => void;
    onClear: () => void;
}

/**
 * Says how many photos the next mark applies to and offers the marks. It is only
 * shown for two or more, so that marking many at once is never a surprise.
 */
export function SelectionBar({ count, allPicked, onPick, onRate, onClearRating, onClear }: SelectionBarProps) {
    return (
        <div className={styles.bar} role="toolbar" aria-label="Selected photos">
            <span className={styles.count} role="status">{count} selected</span>
            <Button size="small" shortcut="P" onClick={onPick}>{allPicked ? 'Unpick' : 'Pick'}</Button>
            <span className={styles.stars}>
                {[1, 2, 3, 4, 5].map(stars => (
                    <button
                        key={stars}
                        type="button"
                        className={styles.star}
                        aria-label={stars === 1 ? 'Rate 1 star' : `Rate ${stars} stars`}
                        onClick={() => onRate(stars)}
                    >
                        <Star size={16} strokeWidth={1.5} aria-hidden="true" />
                    </button>
                ))}
            </span>
            <Button kind="quiet" size="small" shortcut="0" onClick={onClearRating}>No stars</Button>
            <Button kind="quiet" size="small" shortcut="Esc" onClick={onClear}>Clear selection</Button>
        </div>
    );
}
