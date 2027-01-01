import { useEffect, useState, useSyncExternalStore } from 'react';
import type { model } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { PictureStore } from './pictureStore';

/** How long a photo has to stay before its picture is asked for, so that a held arrow key asks for none. */
export const REST_MS = 120;

/** How long a photo has to be shown before a very large pane gets the original. */
export const ORIGINAL_MS = 300;

/** The long edge of the prepared screen picture (image.SizeScreen in the backend). */
const SCREEN_EDGE = 2560;

/**
 * The address of a photo's file. The web view reuses an image it has already shown
 * without asking the server, so the size and time make the address new when a scan
 * finds a replaced file.
 */
export function originalURL(photo: model.Photo): string {
    return `${mediaURL(photo.Path)}&v=${photo.Size}-${encodeURIComponent(String(photo.TakenAt))}`;
}

export const screenURL = (photo: model.Photo) => `${originalURL(photo)}&size=screen`;

/**
 * The photos whose pictures are worth keeping: the current one first, then those
 * likely to be next. direction is where the person last went, 0 if nowhere.
 */
export function nearby(photos: model.Photo[], current: model.Photo, direction: number): model.Photo[] {
    const at = photos.findIndex(p => p.Path === current.Path);
    if (at < 0) return [current];
    const offsets = direction === 0 ? [1, -1, 2, -2] : [1, 2, 3, -1].map(o => o * direction);
    return [current, ...offsets.map(o => photos[at + o]).filter(p => p !== undefined)];
}

// Which way the last move through the list went.
function useDirection(photos: model.Photo[], path: string): number {
    const [last, setLast] = useState({ path: '', direction: 0 });
    if (path !== last.path) {
        const from = photos.findIndex(p => p.Path === last.path);
        const to = photos.findIndex(p => p.Path === path);
        setLast({ path, direction: from < 0 || to < 0 ? 0 : Math.sign(to - from) });
    }
    return last.direction;
}

/** Whether key has stayed the same for the given time. */
export function useRested(key: string, ms: number): boolean {
    const [rested, setRested] = useState('');
    useEffect(() => {
        const timer = setTimeout(() => setRested(key), ms);
        return () => clearTimeout(timer);
    }, [key, ms]);
    return rested === key;
}

interface Wanted {
    /** The photo in the pane, null for none or a video. */
    photo: model.Photo | null;
    /** The list the arrow keys move through. */
    photos: model.Photo[];
    /** Whether the size of a photo is known. Without it, only the original will do. */
    sized: (path: string) => boolean;
    zoomed: boolean;
    /** The long edge of the drawn photo, in screen pixels. */
    edge: number;
}

/**
 * Returns the address to draw the photo from: the sharpest picture that is already
 * decoded, so that the pane is never empty, or the thumbnail until there is one.
 * standIn says that it is the thumbnail, whose size is not the photo's. It also
 * keeps the pictures of the photos around it ready.
 */
export function usePictures({ photo, photos, sized, zoomed, edge }: Wanted): { url: string; standIn: boolean } {
    const [store] = useState(() => new PictureStore());
    useSyncExternalStore(store.subscribe, store.getVersion);
    const path = photo?.Path ?? '';
    const direction = useDirection(photos, path);
    const rested = useRested(path, REST_MS);
    const shownLong = useRested(path, ORIGINAL_MS);

    const known = photo !== null && sized(photo.Path);
    const original = photo ? originalURL(photo) : '';
    const screen = photo && known ? screenURL(photo) : '';
    // The screen picture can fail where the original works. No original is asked
    // for while an arrow key is held, also not at 100%.
    const wantOriginal = known && rested
        && (zoomed || (edge > SCREEN_EDGE && shownLong) || store.state(screen) === 'failed');

    const around = photo && known
        ? nearby(photos, photo, direction).filter(p => !p.IsVideo && sized(p.Path)).map(screenURL)
        : [];
    const load = [...(rested ? around : []), ...(wantOriginal ? [original] : [])];
    // Both lists are made anew each time, so the effect goes by what is in them.
    const loadKey = load.join('\n');
    const aroundKey = around.join('\n');
    useEffect(() => {
        store.keep(loadKey ? loadKey.split('\n') : [], aroundKey ? aroundKey.split('\n') : []);
    }, [store, loadKey, aroundKey]);
    useEffect(() => () => store.keep([]), [store]);

    if (!photo) return { url: '', standIn: false };
    const thumbnail = photo.ThumbnailPath ? mediaURL(photo.ThumbnailPath) : '';
    const sharp = (url: string) => ({ url, standIn: false });
    const standIn = { url: thumbnail, standIn: true };
    // Without the size only the original will do, but not for a photo passed by.
    if (!known) return rested || !thumbnail ? sharp(original) : standIn;
    const ready = (url: string) => store.state(url) === 'ready';
    if (wantOriginal && ready(original)) return sharp(original);
    if (ready(screen)) return sharp(screen);
    if (ready(original)) return sharp(original);
    if (thumbnail) return standIn;
    return sharp(store.state(screen) === 'failed' ? original : screen);
}
