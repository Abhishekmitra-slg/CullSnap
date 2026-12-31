import { useCallback, useEffect, useRef, useState } from 'react';
import { commandFor, runsOn } from '../commands';
import { isShortcutBlocked } from '../shortcuts';
import { displaySize, MIDDLE, panCenter, placePhoto, type Box, type Point, type Size } from '../zoom';

// A press that moves farther than this is a drag and not a click.
const CLICK_SLOP = 4;

// The part of the view that one Shift+arrow press moves across.
const KEY_STEP = 0.15;

const ARROWS: Record<string, Point> = {
    ArrowLeft: { x: -1, y: 0 },
    ArrowRight: { x: 1, y: 0 },
    ArrowUp: { x: 0, y: -1 },
    ArrowDown: { x: 0, y: 1 },
};

interface LoadedPhoto extends Size {
    url: string;
}

interface Drag {
    pointerId: number;
    x: number;
    y: number;
    moved: boolean;
}

// useZoom holds the viewer's zoom. It lives as long as the viewer, not as long as one
// photo, so that the same spot can be compared across a burst of shots.
//
// url is the photo being shown, or an empty string when there is none to zoom.
// faces are the points that the F key steps through, with both coordinates as
// fractions of the photo's width, which is how thumbnail pixels convert without
// knowing the photo's height.
//
// known is the size of the photo itself. With it, zoom does not depend on which
// picture of the photo is loaded; without it the loaded one gives the size.
export function useZoom(url: string, faces: Point[], known?: Size) {
    const [actualSize, setActualSize] = useState(false);
    const [center, setCenter] = useState<Point>(MIDDLE);
    const [view, setView] = useState<Size>({ width: 0, height: 0 });
    const [viewElement, setViewElement] = useState<HTMLDivElement | null>(null);
    const [loaded, setLoaded] = useState<LoadedPhoto | null>(null);
    const [face, setFace] = useState({ url: '', index: -1 });
    const drag = useRef<Drag | null>(null);

    // The size of the last photo stays while the next one loads, because the web view
    // keeps showing the last one until then. Without a photo there is nothing to keep.
    if (!url && loaded) setLoaded(null);
    if (url && known && (loaded?.url !== url || loaded.width !== known.width || loaded.height !== known.height)) {
        setLoaded({ url, width: known.width, height: known.height });
    }

    useEffect(() => {
        if (!viewElement) return;
        const measure = () => setView({ width: viewElement.clientWidth, height: viewElement.clientHeight });
        const observer = new ResizeObserver(measure);
        observer.observe(viewElement);
        measure();
        return () => observer.disconnect();
    }, [viewElement]);

    const measured = loaded !== null && view.width > 0 && view.height > 0;
    const fitted = measured ? displaySize(loaded, view, false, window.devicePixelRatio) : null;
    const full = measured ? displaySize(loaded, view, true, window.devicePixelRatio) : null;
    // On a high-density screen, fit can draw a small photo larger than one pixel per
    // screen pixel. It already shows every pixel, so there is nothing to zoom into,
    // and going to 100% would only make it smaller.
    const canZoom = !fitted || !full || full.width > fitted.width;
    // The wish to zoom is kept while such a photo is shown, for the ones after it.
    const zoomed = actualSize && canZoom;
    const size = zoomed ? full : fitted;
    const box: Box | null = size ? placePhoto(size, view, center) : null;

    const pan = useCallback((dx: number, dy: number) => {
        if (!zoomed || !loaded) return;
        const scaled = displaySize(loaded, view, true, window.devicePixelRatio);
        setCenter(c => panCenter(c, dx, dy, scaled, view));
    }, [zoomed, loaded, view]);

    const fit = useCallback(() => setActualSize(false), []);

    const zoomTo = useCallback((point?: Point) => {
        console.debug('viewer: zoom to 100%', point);
        if (point) setCenter(point);
        setActualSize(true);
    }, []);

    // Like the faces, the point is in parts of the photo's width.
    const zoomToFace = useCallback((point: Point) => {
        const aspect = loaded ? loaded.width / loaded.height : 1;
        zoomTo({ x: point.x, y: point.y * aspect });
    }, [zoomTo, loaded]);

    const nextFace = useCallback(() => {
        if (faces.length === 0) return;
        const index = face.url === url ? (face.index + 1) % faces.length : 0;
        setFace({ url, index });
        zoomToFace(faces[index]);
    }, [faces, face, url, zoomToFace]);

    useEffect(() => {
        if (!url) return;
        // This listens in the capture phase so that it runs before the app's own keys:
        // Shift+arrow pans a zoomed photo instead of moving to another one.
        const onKeyDown = (e: KeyboardEvent) => {
            if (isShortcutBlocked(e)) return;
            const command = commandFor(e, c =>
                c.zoom === 'zoomable' ? canZoom : c.zoom === 'zoomed' && (c.id === 'view.zoom.end' ? actualSize : zoomed));
            const arrow = ARROWS[e.key];
            if (!command) return;
            if (!runsOn(command, e)) {
                e.preventDefault();
                e.stopImmediatePropagation();
                return;
            }
            if (command.id.startsWith('view.pan.') && arrow) {
                pan(arrow.x * view.width * KEY_STEP, arrow.y * view.height * KEY_STEP);
            } else if (command.id === 'view.zoom') {
                if (actualSize) fit();
                else zoomTo();
            } else if (command.id === 'view.zoom.end') {
                fit();
            } else if (command.id === 'view.face' && faces.length > 0) {
                nextFace();
            } else {
                return;
            }
            e.preventDefault();
            e.stopImmediatePropagation();
        };
        window.addEventListener('keydown', onKeyDown, true);
        return () => window.removeEventListener('keydown', onKeyDown, true);
    }, [url, actualSize, zoomed, canZoom, faces, view, pan, fit, zoomTo, nextFace]);

    const onLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
        // A smaller picture of the photo may be what loaded.
        if (known) return;
        const { naturalWidth: width, naturalHeight: height } = e.currentTarget;
        setLoaded(width > 0 && height > 0 ? { url, width, height } : null);
    };

    const onError = () => {
        if (!known) setLoaded(null);
    };

    // Handlers for the element that is drawn at the photo's size and position.
    const photoHandlers = {
        onPointerDown: (e: React.PointerEvent<HTMLDivElement>) => {
            if (e.button !== 0) return;
            // Capture keeps a drag going when the pointer leaves the photo.
            e.currentTarget.setPointerCapture?.(e.pointerId);
            drag.current = { pointerId: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
        },
        onPointerMove: (e: React.PointerEvent<HTMLDivElement>) => {
            const d = drag.current;
            if (!d || d.pointerId !== e.pointerId) return;
            const dx = e.clientX - d.x;
            const dy = e.clientY - d.y;
            if (!d.moved && Math.hypot(dx, dy) <= CLICK_SLOP) return;
            drag.current = { ...d, x: e.clientX, y: e.clientY, moved: true };
            // The photo follows the pointer, so the center moves the other way.
            pan(-dx, -dy);
        },
        onPointerUp: (e: React.PointerEvent<HTMLDivElement>) => {
            const d = drag.current;
            if (!d || d.pointerId !== e.pointerId) return;
            drag.current = null;
            if (d.moved || !canZoom) return;
            if (zoomed) {
                fit();
                return;
            }
            const rect = e.currentTarget.getBoundingClientRect();
            zoomTo(rect.width > 0 && rect.height > 0
                ? { x: (e.clientX - rect.left) / rect.width, y: (e.clientY - rect.top) / rect.height }
                : MIDDLE);
        },
        onPointerCancel: () => { drag.current = null; },
    };

    return {
        zoomed,
        canZoom,
        box,
        // The size belongs to the photo being shown, not to the one before it.
        ready: loaded?.url === url && url !== '',
        natural: loaded,
        viewRef: setViewElement,
        /** The room there is for the photo; 0 by 0 until it is measured. */
        view,
        photoHandlers,
        onWheel: (e: React.WheelEvent) => pan(e.deltaX, e.deltaY),
        onLoad,
        onError,
        fit,
        zoomTo,
        nextFace,
        zoomToFace,
    };
}
