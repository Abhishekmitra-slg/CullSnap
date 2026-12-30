import { useState } from 'react';

interface ThumbnailProps {
    src: string;
    alt: string | undefined;
}

// Shows a shimmer until the picture is there. The shimmer has to end for every
// picture, also for one that can't be shown: as long as it runs, the webview draws
// new frames, and on macOS its memory grows by about 40 MB a minute.
export function Thumbnail({ src, alt }: ThumbnailProps) {
    // Kept in state, because React drops a class that is added to the element by
    // hand as soon as it sets className again.
    const [settled, setSettled] = useState(false);
    const settle = () => setSettled(true);

    return (
        <img
            src={src}
            alt={alt}
            className={`thumbnail-image ${settled ? '' : 'loading'}`}
            loading="lazy"
            decoding="async"
            onLoad={settle}
            onError={settle}
        />
    );
}
