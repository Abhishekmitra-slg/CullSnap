import { useEffect, useLayoutEffect, useRef } from 'react';
import type { model } from '../../wailsjs/go/models';

// What shows that the person has taken over.
const INPUT = ['keydown', 'pointerdown', 'wheel'] as const;

/**
 * Keeps a newly opened folder on the first photo shown, until the person does
 * something. The first photo is chosen as the folder is read, in name order, and
 * the capture times, which the order goes by, arrive later.
 */
export function useStartAtTop(dir: string, first: model.Photo | undefined, current: string, show: (photo: model.Photo) => void) {
    const seen = useRef('');
    const untouched = useRef(false);
    useEffect(() => {
        const touched = () => { untouched.current = false; };
        for (const type of INPUT) window.addEventListener(type, touched, { capture: true, passive: true });
        return () => {
            for (const type of INPUT) window.removeEventListener(type, touched, { capture: true });
        };
    }, []);
    useLayoutEffect(() => {
        if (seen.current !== dir) {
            seen.current = dir;
            untouched.current = true;
        }
        if (untouched.current && first && first.Path !== current) show(first);
    });
}
