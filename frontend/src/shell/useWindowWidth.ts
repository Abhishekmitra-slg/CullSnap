import { useEffect, useState } from 'react';

/** The width of the window, at most one change per frame. */
export function useWindowWidth(): number {
    const [width, setWidth] = useState(() => window.innerWidth);
    useEffect(() => {
        let frame = 0;
        const onResize = () => {
            if (frame) return;
            frame = requestAnimationFrame(() => {
                frame = 0;
                setWidth(window.innerWidth);
            });
        };
        window.addEventListener('resize', onResize);
        return () => {
            window.removeEventListener('resize', onResize);
            if (frame) cancelAnimationFrame(frame);
        };
    }, []);
    return width;
}
