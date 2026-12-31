import type { ReactNode } from 'react';

/** A message that stays until the user dismisses it. */
export function Notice({ children, onDismiss, actions }: {
    children: ReactNode;
    onDismiss: () => void;
    /** Answers to the message, shown before Dismiss. */
    actions?: ReactNode;
}) {
    return (
        <div className="dedupe-notice" role="status">
            <span>{children}</span>
            {actions}
            <button className="btn" onClick={onDismiss}>Dismiss</button>
        </div>
    );
}
