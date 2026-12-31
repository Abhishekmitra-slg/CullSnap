import type {ReactElement, ReactNode} from 'react';
import {Menu as Base} from '@base-ui/react/menu';
import {Kbd} from '../Kbd/Kbd';
import styles from './Menu.module.css';

/** One line of a menu. */
export interface MenuItem {
    label: string;
    icon?: ReactNode;
    shortcut?: string;
    onSelect: () => void;
    disabled?: boolean;
    danger?: boolean;
}

interface MenuProps {
    /** The button that opens the menu. */
    trigger: ReactElement<Record<string, unknown>>;
    /** Names the menu for screen readers. */
    label: string;
    items: MenuItem[];
}

/**
 * A menu of actions below a button. It never sets aria-modal: Base UI keeps the
 * keys typed in it from reaching the window, so they can't rate a photo.
 */
export function Menu({trigger, label, items}: MenuProps) {
    return (
        <Base.Root>
            <Base.Trigger render={trigger} />
            <Base.Portal>
                <Base.Positioner className={styles.positioner} sideOffset={4} align="start">
                    <Base.Popup className={styles.popup} aria-label={label}>
                        {items.map(item => (
                            <Base.Item
                                key={item.label}
                                className={`${styles.item} ${item.danger ? styles.danger : ''}`}
                                disabled={item.disabled}
                                onClick={item.onSelect}
                                label={item.label}
                            >
                                <span className={styles.icon}>{item.icon}</span>
                                <span className={styles.label}>{item.label}</span>
                                {item.shortcut && <Kbd keys={item.shortcut} />}
                            </Base.Item>
                        ))}
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
