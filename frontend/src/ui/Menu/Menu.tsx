import {useMemo, useRef, type FocusEvent, type ReactElement, type ReactNode} from 'react';
import {Menu as Base} from '@base-ui/react/menu';
import {Check} from 'lucide-react';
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
    /** Makes the line a switch and says which way it is. */
    checked?: boolean;
}

type MenuProps = {
    /** Names the menu for screen readers. */
    label: string;
    items: MenuItem[];
} & ({
    /** The button that opens the menu. */
    trigger: ReactElement<Record<string, unknown>>;
    at?: never;
    onClose?: never;
} | {
    trigger?: never;
    /** For a menu without a button, such as after a right click: its corner in the window. */
    at: {x: number; y: number};
    /** Render the menu only while it is open. The caller gives the focus back. */
    onClose: () => void;
});

/**
 * A menu of actions, below a button or at a point. It never sets aria-modal: Base
 * UI keeps the keys typed in it from reaching the window, so they can't rate a photo.
 */
export function Menu({trigger, at, onClose, label, items}: MenuProps) {
    const x = at?.x;
    const y = at?.y;
    const point = useMemo(() => x === undefined || y === undefined
        ? undefined
        : {getBoundingClientRect: () => new DOMRect(x, y, 0, 0)}, [x, y]);
    // Opened at a point, the menu itself takes the focus. It goes on to the first
    // line, once, so that Enter picks it as it does in a menu opened from a button.
    const entered = useRef(false);
    const enter = (event: FocusEvent<HTMLElement>) => {
        if (entered.current || event.target !== event.currentTarget) return;
        entered.current = true;
        event.currentTarget.querySelector<HTMLElement>('[role^="menuitem"]')?.focus();
    };
    const hasIcons = items.some(item => item.icon || item.checked !== undefined);
    return (
        <Base.Root {...(point && {open: true, modal: false, onOpenChange: (open: boolean) => { if (!open) onClose?.(); }})}>
            {trigger && <Base.Trigger render={trigger} />}
            <Base.Portal>
                <Base.Positioner
                    className={styles.positioner}
                    align="start"
                    {...(point
                        // Moved, not flipped, if it would not fit there.
                        ? {anchor: point, positionMethod: 'fixed', collisionPadding: 8, collisionAvoidance: {side: 'shift', align: 'shift'}}
                        : {sideOffset: 4})}
                >
                    <Base.Popup className={styles.popup} aria-label={label} {...(point && {finalFocus: false, onFocus: enter})}>
                        {items.map(item => {
                            const content = <>
                                {hasIcons && <span className={styles.icon}>{item.checked ? <Check size={14} strokeWidth={1.5} aria-hidden="true" /> : item.icon}</span>}
                                <span className={styles.label}>{item.label}</span>
                                {item.shortcut && <Kbd keys={item.shortcut} />}
                            </>;
                            const line = {
                                className: `${styles.item} ${item.danger ? styles.danger : ''}`,
                                disabled: item.disabled,
                                label: item.label,
                            };
                            return item.checked === undefined
                                ? <Base.Item key={item.label} {...line} onClick={item.onSelect}>{content}</Base.Item>
                                : <Base.CheckboxItem key={item.label} {...line} closeOnClick checked={item.checked} onCheckedChange={item.onSelect}>{content}</Base.CheckboxItem>;
                        })}
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
