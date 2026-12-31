import type {ComponentPropsWithRef, ReactNode} from 'react';
import {ariaShortcut} from '../../platform';
import {Tooltip} from '../Tooltip/Tooltip';
import styles from './IconButton.module.css';

export interface IconButtonProps extends Omit<ComponentPropsWithRef<'button'>, 'children' | 'aria-label'> {
    /** What the button does. Read by screen readers and shown as its tooltip. */
    label: string;
    icon: ReactNode;
    shortcut?: string;
    /** For a button that switches something on and off. */
    pressed?: boolean;
}

/** A button that shows only an icon. */
export function IconButton({label, icon, shortcut, pressed, className, ...rest}: IconButtonProps) {
    return (
        <Tooltip content={label} shortcut={shortcut}>
            <button
                type="button"
                {...rest}
                className={[styles.button, className].filter(Boolean).join(' ')}
                aria-label={label}
                aria-pressed={pressed}
                // The tooltip shows the key to the eye only.
                aria-keyshortcuts={shortcut && ariaShortcut(shortcut)}
            >
                {icon}
            </button>
        </Tooltip>
    );
}
