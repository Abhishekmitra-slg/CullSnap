import { X } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { Kbd } from '../ui/Kbd/Kbd';
import styles from './KeysHint.module.css';

/** One line with the keys that culling needs, until it is closed. */
export function KeysHint({ onShowAll, onClose }: { onShowAll: () => void; onClose: () => void }) {
    return (
        <aside className={styles.hint} aria-label="Main keys">
            <span><Kbd keys="P" /> pick</span>
            <span><Kbd keys="X" /> reject</span>
            <span><Kbd keys="1" /> to <Kbd keys="5" /> stars</span>
            <span><Kbd keys="E" /> large photo</span>
            <span><Kbd keys="G" /> grid</span>
            <Button kind="quiet" size="small" onClick={onShowAll}>All shortcuts</Button>
            <IconButton className={styles.close} label="Close the key hints" icon={<X size={16} strokeWidth={1.5} />} onClick={onClose} />
        </aside>
    );
}
