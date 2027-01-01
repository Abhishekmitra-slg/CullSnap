import type {ComponentPropsWithRef, ReactNode} from 'react';
import {Loader} from 'lucide-react';
import {Kbd} from '../Kbd/Kbd';
import styles from './Button.module.css';

export interface ButtonProps extends ComponentPropsWithRef<'button'> {
    /** primary is for the one main action on screen. */
    kind?: 'primary' | 'plain' | 'quiet' | 'danger';
    size?: 'small' | 'medium';
    icon?: ReactNode;
    /** The key that does the same, shown beside the label. */
    shortcut?: string;
    /** Working: ignores clicks, but keeps its width and the focus. */
    busy?: boolean;
}

/** A button with a text label. */
export function Button({kind = 'plain', size = 'medium', icon, shortcut, busy, className, children, onClick, ...rest}: ButtonProps) {
    return (
        <button
            type="button"
            {...rest}
            className={[styles.button, styles[kind], styles[size], className].filter(Boolean).join(' ')}
            // Not "disabled", which would move the focus away.
            aria-disabled={busy || rest['aria-disabled'] || undefined}
            aria-busy={busy || undefined}
            onClick={busy ? event => event.preventDefault() : onClick}
        >
            <span className={styles.content}>
                {icon}
                {children}
                {shortcut && <Kbd keys={shortcut} />}
            </span>
            {busy && <Loader className={styles.spinner} size={16} strokeWidth={1.5} aria-hidden="true" />}
            <span className={styles.status} role="status">{busy ? 'Working' : ''}</span>
        </button>
    );
}
