import { useEffect, useRef, useState } from 'react';
import { Ban, Check, Star, StarOff, X } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import styles from './SelectionBar.module.css';

// Below this width the buttons drop their words, so that the bar stays one line.
const WORDS_NEED = 520;
// Below this one the count is a number alone.
const SENTENCE_NEEDS = 340;
// Below this one they drop their key hints too.
const KEYS_NEED = 380;

export interface SelectionBarProps {
    count: number;
    /** Then the pick button takes the picks away. */
    allPicked: boolean;
    onPick: () => void;
    onReject: () => void;
    onRate: (stars: number) => void;
    onClearRating: () => void;
    onClear: () => void;
}

/**
 * Says how many photos the next mark applies to and offers the marks. It is only
 * shown for two or more, so that marking many at once is never a surprise.
 */
export function SelectionBar({ count, allPicked, onPick, onReject, onRate, onClearRating, onClear }: SelectionBarProps) {
    const ref = useRef<HTMLDivElement>(null);
    const [width, setWidth] = useState(WORDS_NEED);
    useEffect(() => {
        if (!ref.current) return;
        const observer = new ResizeObserver(entries => {
            for (const entry of entries) setWidth(entry.contentRect.width);
        });
        observer.observe(ref.current);
        return () => observer.disconnect();
    }, []);
    const words = width >= WORDS_NEED;
    const key = (name: string) => width >= KEYS_NEED ? name : undefined;
    const icon = { size: 14, strokeWidth: 1.5, 'aria-hidden': true } as const;
    const pick = allPicked ? 'Unpick' : 'Pick';

    return (
        <div ref={ref} className={styles.bar} role="toolbar" aria-label="Selected photos">
            <span className={styles.count} role="status">
                {count}<span className={width < SENTENCE_NEEDS ? styles.unseen : undefined}> selected</span>
            </span>
            <Button size="small" shortcut={key('P')} aria-label={pick} title={pick} icon={words ? undefined : <Check {...icon} />} onClick={onPick}>
                {words && pick}
            </Button>
            <Button size="small" shortcut={key('X')} aria-label="Reject" title="Reject" icon={words ? undefined : <Ban {...icon} />} onClick={onReject}>
                {words && 'Reject'}
            </Button>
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
            <Button kind="quiet" size="small" shortcut={key('0')} aria-label="No stars" title="No stars" icon={words ? undefined : <StarOff {...icon} />} onClick={onClearRating}>
                {words && 'No stars'}
            </Button>
            <Button kind="quiet" size="small" shortcut={key('Esc')} aria-label="Clear selection" title="Clear selection" icon={words ? undefined : <X {...icon} />} onClick={onClear}>
                {words && 'Clear selection'}
            </Button>
        </div>
    );
}
