// The geometry of the viewer's fit and 100% views. It is kept apart from the
// components so that it can be tested without a layout engine.

export interface Size {
    width: number;
    height: number;
}

// A point on a photo as fractions of its width and height. Fractions keep the same
// spot in view when the next photo has another resolution or orientation.
export interface Point {
    x: number;
    y: number;
}

export interface Box extends Size {
    left: number;
    top: number;
}

export const MIDDLE: Point = { x: 0.5, y: 0.5 };

// displaySize is the size in CSS pixels at which a photo is drawn. At 100% one photo
// pixel covers one screen pixel, so a high-density screen needs fewer CSS pixels.
// Fit never enlarges a small photo.
export function displaySize(natural: Size, view: Size, actualSize: boolean, pixelRatio: number): Size {
    const scale = actualSize
        ? 1 / (pixelRatio || 1)
        : Math.min(1, view.width / natural.width, view.height / natural.height);
    return { width: natural.width * scale, height: natural.height * scale };
}

// clampAxis moves a center so that the photo never leaves a gap at an edge. A side
// that fits in the view stays in the middle.
function clampAxis(center: number, size: number, view: number): number {
    if (size <= view) return 0.5;
    const half = view / 2 / size;
    return Math.min(1 - half, Math.max(half, center));
}

export function clampCenter(center: Point, size: Size, view: Size): Point {
    return {
        x: clampAxis(center.x, size.width, view.width),
        y: clampAxis(center.y, size.height, view.height),
    };
}

// placePhoto returns where to draw a photo so that the center is in the middle of the
// view, as far as the edges allow. Whole pixels keep a 100% view sharp.
export function placePhoto(size: Size, view: Size, center: Point): Box {
    const { x, y } = clampCenter(center, size, view);
    return {
        left: Math.round(view.width / 2 - x * size.width),
        top: Math.round(view.height / 2 - y * size.height),
        width: size.width,
        height: size.height,
    };
}

/**
 * How a photo is drawn in a view, fitted or at 100%, for the large view and for
 * Compare. Nothing is drawn while the photo or the view has no size yet.
 */
export function zoomBox(natural: Size | null, view: Size, actualSize: boolean, center: Point, pixelRatio: number) {
    const measured = natural !== null && view.width > 0 && view.height > 0;
    const fitted = measured ? displaySize(natural, view, false, pixelRatio) : null;
    const full = measured ? displaySize(natural, view, true, pixelRatio) : null;
    // On a high-density screen, fit can draw a small photo larger than one pixel per
    // screen pixel. It already shows every pixel, so there is nothing to zoom into,
    // and going to 100% would only make it smaller.
    const canZoom = !fitted || !full || full.width > fitted.width;
    // The wish to zoom is kept while such a photo is shown, for the ones after it.
    const zoomed = actualSize && canZoom;
    const size = zoomed ? full : fitted;
    const box: Box | null = size ? placePhoto(size, view, center) : null;
    return { canZoom, zoomed, full, box };
}

// panCenter moves the view by a distance in CSS pixels. It starts from the clamped
// center, so that a pan away from an edge takes effect at once.
export function panCenter(center: Point, dx: number, dy: number, size: Size, view: Size): Point {
    const from = clampCenter(center, size, view);
    return clampCenter({ x: from.x + dx / size.width, y: from.y + dy / size.height }, size, view);
}
