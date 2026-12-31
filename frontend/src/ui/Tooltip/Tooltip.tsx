import type {ReactElement, ReactNode} from 'react';
import {Tooltip as Base} from '@base-ui/react/tooltip';
import {Kbd} from '../Kbd/Kbd';
import styles from './Tooltip.module.css';

interface TooltipProps {
    content: ReactNode;
    shortcut?: string;
    /** The element that has the tooltip. It has to pass its props on to a button or link. */
    children: ReactElement<Record<string, unknown>>;
}

/** A short label shown while an element is pointed at or focused. */
export function Tooltip({content, shortcut, children}: TooltipProps) {
    return (
        <Base.Root>
            <Base.Trigger render={children} />
            <Base.Portal>
                <Base.Positioner className={styles.positioner} sideOffset={6}>
                    <Base.Popup className={styles.popup}>
                        {content}
                        {shortcut && <Kbd keys={shortcut} />}
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
