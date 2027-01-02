import {useEffect, useRef, useState, type ReactNode, type RefObject} from 'react';
import {Dialog as Base} from '@base-ui/react/dialog';
import {X} from 'lucide-react';
import {clickedWithoutFocus} from '../../focusOpener';
import {askerNow, askerTaken} from './askedBy';
import styles from './Dialog.module.css';

export interface DialogProps {
    title: string;
    /** A picture before the title, for the eye only. */
    icon?: ReactNode;
    /**
     * A message that has to be answered: an alertdialog that only its buttons and
     * Escape close, without the close button.
     */
    alert?: boolean;
    description?: ReactNode;
    size?: 'small' | 'medium' | 'large' | 'wide';
    /** The page of the guide that F1 opens over it. */
    guide?: string;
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
export function Dialog({title, icon, alert = false, description, size = 'medium', guide, onClose, dismissible = true, footer, initialFocus, children}: DialogProps) {
    const [opener] = useState(clickedWithoutFocus);
    const [askedBy] = useState(askerNow);
    const popup = useRef<HTMLDivElement>(null);
    useEffect(() => { if (askedBy) askerTaken(); }, [askedBy]);
    return (
        <Base.Root
            open
            disablePointerDismissal={!dismissible || alert}
            onOpenChange={(open, details) => {
                if (open) return;
                if (dismissible) onClose();
                else details.cancel();
            }}
        >
            <Base.Portal>
                <Base.Backdrop className={styles.backdrop} />
                <Base.Popup ref={popup} className={`${styles.popup} ${styles[size]}`} aria-modal="true" data-guide={guide} initialFocus={askedBy ? popup : initialFocus} {...(opener && {finalFocus: () => (opener.isConnected ? opener : true)})} {...(alert && {role: 'alertdialog'})}>
                    <div className={styles.header}>
                        <Base.Title className={styles.title}>
                            {icon && <span className={styles.icon} aria-hidden="true">{icon}</span>}
                            {title}
                        </Base.Title>
                        {/* No tooltip: it would open with the dialog's focus and take the first Escape. */}
                        {dismissible && !alert && (
                            <button type="button" className={styles.close} aria-label="Close" onClick={onClose}>
                                <X size={16} strokeWidth={1.5} />
                            </button>
                        )}
                    </div>
                    {askedBy && <p className={styles.askedBy}>Opened at {askedBy}’s request.</p>}
                    {description && <Base.Description>{description}</Base.Description>}
                    <div className={styles.body}>{children}</div>
                    {footer && <div className={styles.footer}>{footer}</div>}
                </Base.Popup>
            </Base.Portal>
        </Base.Root>
    );
}
