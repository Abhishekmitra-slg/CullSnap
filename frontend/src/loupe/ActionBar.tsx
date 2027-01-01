import { useEffect, useRef, useState } from 'react';
import { Ban, Check, EllipsisVertical, Star } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { Menu } from '../ui/Menu/Menu';
import styles from './ActionBar.module.css';

// Below this width the buttons show their icon alone, so that the bar stays one line.
const WORDS_NEED = 420;

export interface ActionBarProps {
    /** How many photos the next mark applies to. */
    count: number;
    /** Whether all of them are picked, or rejected. */
    picked: boolean;
    rejected: boolean;
    /** The stars they all have, or 0. */
    stars: number;
    /** What else is to know about the marks of the photo. */
    note?: string;
    advance: boolean;
    onAdvance: (advance: boolean) => void;
    /** Whether the photos are in a strip and not in a grid. */
    strip: boolean;
    onStrip: (strip: boolean) => void;
    onPick: () => void;
    onReject: () => void;
    onRate: (stars: number) => void;
}

/**
 * The marks of the photo on screen, below it. It is part of the layout, so that
 * it never covers any of the picture.
 */
export function ActionBar({ count, picked, rejected, stars, note, advance, onAdvance, strip, onStrip, onPick, onReject, onRate }: ActionBarProps) {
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
    const icon = { size: 14, strokeWidth: 1.5, 'aria-hidden': true } as const;
    const none = count === 0;

    return (
        <div ref={ref} className={styles.bar} role="toolbar" aria-label="Mark photo">
            <Button size="small" shortcut="P" className={picked ? styles.picked : undefined} aria-pressed={picked} disabled={none}
                // The name holds what is written on the button, its key among it.
                aria-label={words ? 'Pick P' : 'Pick'} title="Pick" icon={<Check {...icon} />} onClick={onPick}>
                {words && 'Pick '}
            </Button>
            <span className={styles.stars} title="Keys 1 to 5, and 0 for none">
                {[1, 2, 3, 4, 5].map(n => (
                    <button
                        key={n}
                        type="button"
                        className={n <= stars ? `${styles.star} ${styles.given}` : styles.star}
                        aria-label={n === 1 ? 'Rate 1 star' : `Rate ${n} stars`}
                        aria-pressed={n === stars}
                        disabled={none}
                        onClick={() => onRate(n)}
                    >
                        <Star size={16} strokeWidth={1.5} aria-hidden="true" />
                    </button>
                ))}
            </span>
            <Button size="small" shortcut="X" className={rejected ? styles.rejected : undefined} aria-pressed={rejected} disabled={none}
                aria-label={words ? 'Reject X' : 'Reject'} title="Reject" icon={<Ban {...icon} />} onClick={onReject}>
                {words && 'Reject '}
            </Button>
            {note && <span className={styles.note} role="status">{note}</span>}
            {count > 1 && (
                <span className={styles.count} role="status">
                    {count}<span className={words ? undefined : styles.unseen}> selected</span>
                </span>
            )}
            <Menu
                label="Marking options"
                trigger={<IconButton label="Marking options" icon={<EllipsisVertical size={16} strokeWidth={1.5} />} />}
                items={[
                    { label: 'Advance after marking', checked: advance, onSelect: () => onAdvance(!advance) },
                    { label: 'Filmstrip instead of the grid', checked: strip, onSelect: () => onStrip(!strip) },
                ]}
            />
        </div>
    );
}
