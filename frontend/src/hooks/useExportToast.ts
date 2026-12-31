import { useEffect, useState } from 'react';

/** A message about an export that goes away by itself. */
export function useExportToast(): { message: string | null; announce: (count: number) => void } {
    // An object, so that the same message again starts its time again.
    const [toast, setToast] = useState<{ text: string } | null>(null);

    useEffect(() => {
        if (!toast) return;
        const timer = setTimeout(() => setToast(null), 3000);
        return () => clearTimeout(timer);
    }, [toast]);

    return {
        message: toast?.text ?? null,
        announce: count => setToast({ text: `Exported ${count} ${count === 1 ? 'item' : 'items'}` }),
    };
}
