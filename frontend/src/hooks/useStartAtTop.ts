import { useEffect, useLayoutEffect, useRef, type RefObject } from 'react';
import type { model } from '../../wailsjs/go/models';

// What shows that the person has taken over.
const INPUT = ['keydown', 'pointerdown', 'wheel'] as const;

/**
 * Whether the person has done nothing yet since this folder was opened. A ref,
 * so that the first key or click draws nothing again: read it in effects.
 */
export function useUntouched(dir: string): RefObject<boolean> {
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
    }, [dir]);
    return untouched;
}

/**
 * Keeps a newly opened folder on the first photo shown, until the person does
 * something. The first photo is chosen as the folder is read, in name order, and
 * the capture times, which the order goes by, arrive later.
 */
export function useStartAtTop(
    untouched: RefObject<boolean>, first: model.Photo | undefined, current: string, show: (photo: model.Photo) => void,
) {
    useLayoutEffect(() => {
        if (untouched.current && first && first.Path !== current) show(first);
    });
}
