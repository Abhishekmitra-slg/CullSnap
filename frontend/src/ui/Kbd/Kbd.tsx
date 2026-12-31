import {shortcutLabel} from '../../platform';
import styles from './Kbd.module.css';

/** A key or key combination, written as this system writes it. */
export function Kbd({keys}: {keys: string}) {
    return <kbd className={styles.kbd}>{shortcutLabel(keys)}</kbd>;
}
