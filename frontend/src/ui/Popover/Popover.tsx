import type {ReactNode} from 'react';
import {Popover as Base} from '@base-ui/react/popover';
import styles from './Popover.module.css';

interface PopoverProps {
    /** What the button shows. */
    trigger: ReactNode;
    /** Names the button for screen readers, if what it shows doesn't. */
    label?: string;
    triggerClassName?: string;
    /** The heading of what opens. */
    title: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    children: ReactNode;
}

/** A button that opens a small panel above itself, closed by Escape or a click elsewhere. */
export function Popover({trigger, label, triggerClassName, title, open, onOpenChange, children}: PopoverProps) {
    return (
        <Base.Root open={open} onOpenChange={next => onOpenChange(next)}>
            <Base.Trigger className={triggerClassName} aria-label={label}>{trigger}</Base.Trigger>
            <Base.Portal>
                <Base.Positioner className={styles.positioner} side="top" align="end" sideOffset={6}>
                    <Base.Popup className={styles.popup} data-popover="">
                        <Base.Title className={styles.title}>{title}</Base.Title>
                        {children}
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
