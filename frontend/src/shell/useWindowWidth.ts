import { useEffect, useState } from 'react';

/**
 * The width of the window. It is taken as soon as the window says it changed, not
 * in the next frame: the Mac's web view draws no frames while the window is
 * covered, and the panes stayed sized for the old width.
 */
export function useWindowWidth(): number {
    const [width, setWidth] = useState(() => window.innerWidth);
    useEffect(() => {
        const onResize = () => setWidth(window.innerWidth);
        window.addEventListener('resize', onResize);
        return () => window.removeEventListener('resize', onResize);
    }, []);
    return width;
}
