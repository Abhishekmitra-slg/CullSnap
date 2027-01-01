import { BLADES, PICKED } from './shapes';
import styles from './Logo.module.css';

/**
 * The logo without its tile, in the colours of the theme. It is hidden from
 * screen readers, because the name or a heading always stands beside it.
 */
export function Logo({ size }: { size: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 100 100" aria-hidden="true" focusable="false">
            <path className={styles.blades} d={BLADES} />
            <path className={styles.picked} d={PICKED} />
        </svg>
    );
}
