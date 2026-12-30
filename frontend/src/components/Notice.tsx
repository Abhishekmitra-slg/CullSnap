import type { ReactNode } from 'react';

/** A message that stays until the user dismisses it. */
export function Notice({ children, onDismiss }: { children: ReactNode; onDismiss: () => void }) {
    return (
        <div className="dedupe-notice" role="status">
            <span>{children}</span>
            <button className="btn" onClick={onDismiss}>Dismiss</button>
        </div>
    );
}
