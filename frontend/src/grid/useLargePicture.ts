import { useEffect, useState } from 'react';
import { mediaURL } from '../mediaURL';

/** The width of a thumbnail: a picture drawn wider than this needs a larger one. */
const THUMBNAIL_WIDTH = 300;

/**
 * Returns the address of a sharper picture of the photo, once it has been decoded,
 * so that it can replace the thumbnail without a blank frame. path is '' if there
 * is none to ask for. While the grid scrolls nothing new is asked for.
 */
export function useLargePicture(path: string, side: number, scrolling: boolean): string | undefined {
    const wanted = path !== '' && side * window.devicePixelRatio > THUMBNAIL_WIDTH;
    const [loaded, setLoaded] = useState<{ path: string; url: string }>();
    const ready = loaded?.path === path;

    useEffect(() => {
        if (!wanted || ready || scrolling) return;
        const image = new Image();
        // jsdom has no decode.
        if (!image.decode) return;
        const url = `${mediaURL(path)}&size=large`;
        let settled = false;
        let left = false;
        image.src = url;
        image.decode().then(
            () => {
                settled = true;
                if (!left) setLoaded({ path, url });
            },
            () => {
                settled = true;
                // The address holds a secret, so only the path is logged.
                if (!left) console.debug('[grid] no larger picture:', path);
            });
        return () => {
            left = true;
            // Gives up the request, so that the app does not make a picture nobody sees.
            if (!settled) image.src = '';
        };
    }, [path, wanted, ready, scrolling]);

    return wanted && ready ? loaded.url : undefined;
}
