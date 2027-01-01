import { useCallback, useState } from 'react';

/** The dialogs of the main screen that it opens and closes itself. */
export type DialogName = 'settings' | 'about' | 'help' | 'addPhotos' | 'whatsNew' | 'reanalyze' | 'aiOnboarding' | 'people' | 'commandBox' | 'shortcuts';

/** Which dialogs are open. Several can be at once, such as Settings and the setup of AI scoring. */
export function useDialogs() {
    const [open, setOpen] = useState<ReadonlySet<DialogName>>(new Set());

    const show = useCallback((name: DialogName) => setOpen(prev => new Set(prev).add(name)), []);
    const close = useCallback((name: DialogName) => setOpen(prev => {
        const next = new Set(prev);
        next.delete(name);
        return next;
    }), []);

    return { isOpen: (name: DialogName) => open.has(name), show, close };
}
