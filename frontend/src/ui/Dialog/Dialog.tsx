import type {ReactNode, RefObject} from 'react';
import {Dialog as Base} from '@base-ui/react/dialog';
import {X} from 'lucide-react';
import styles from './Dialog.module.css';

export interface DialogProps {
    title: string;
    description?: ReactNode;
    size?: 'small' | 'medium' | 'large';
    onClose: () => void;
    /** false: Escape and clicks outside do nothing, only buttons close. For work that must not be left. */
    dismissible?: boolean;
    footer?: ReactNode;
    /** What gets the focus when the dialog opens. The first control, if not given. */
    initialFocus?: RefObject<HTMLElement | null>;
    children?: ReactNode;
}

/**
 * A modal dialog. Render it only while it is open. It gives the focus back when it
 * is removed, and sets aria-modal, which keeps the photo shortcuts off behind it.
 */
export function Dialog({title, description, size = 'medium', onClose, dismissible = true, footer, initialFocus, children}: DialogProps) {
    return (
        <Base.Root
            open
            disablePointerDismissal={!dismissible}
            onOpenChange={(open, details) => {
                if (open) return;
                if (dismissible) onClose();
                else details.cancel();
            }}
        >
            <Base.Portal>
                <Base.Backdrop className={styles.backdrop} />
                <Base.Popup className={`${styles.popup} ${styles[size]}`} aria-modal="true" initialFocus={initialFocus}>
                    <div className={styles.header}>
                        <Base.Title className={styles.title}>{title}</Base.Title>
                        {/* No tooltip: it would open with the dialog's focus and take the first Escape. */}
                        {dismissible && (
                            <button type="button" className={styles.close} aria-label="Close" onClick={onClose}>
                                <X size={16} strokeWidth={1.5} />
                            </button>
                        )}
                    </div>
                    {description && <Base.Description className={styles.description}>{description}</Base.Description>}
                    <div className={styles.body}>{children}</div>
                    {footer && <div className={styles.footer}>{footer}</div>}
                </Base.Popup>
            </Base.Portal>
        </Base.Root>
    );
}
