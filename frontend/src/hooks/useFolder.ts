import { useCallback, useEffect, useRef, useState } from 'react';
import { PreloadThumbnailsForPhotos, ScanDirectory } from '../../wailsjs/go/app/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { useBackendEvent } from './useBackendEvent';

/** How far the thumbnails of the open folder are. */
export interface ThumbProgress {
    current: number;
    total: number;
    heicCount?: number;
    heicDecoder?: string;
}

/** One load of a folder, from the first batch of photos to the thumbnails. */
export interface FolderLoad {
    dir: string;
    /** Reports whether a newer load has started. A stale load must not change any state. */
    isStale: () => boolean;
    /** Everything found so far. */
    photos: () => model.Photo[];
}

/** The open folder and its photos. */
export interface Folder {
    dir: string;
    photos: model.Photo[];
    /**
     * The folder that the shown photos came from. It stays behind dir while a new
     * folder is read, and the old photos are still on screen.
     */
    photosDir: string;
    loading: boolean;
    thumbProgress: ThumbProgress | null;
    /** How many folders or files the scan could not read. */
    unreadable: number;
    videoToolsMissing: boolean;
    dismissUnreadable: () => void;
    dismissVideoToolsMissing: () => void;
    /** Reads a folder. Resolves to null if the scan failed or a newer one replaced it. */
    scan: (dir: string) => Promise<FolderLoad | null>;
    /** Ends the loading state, then creates the thumbnails. */
    finish: (load: FolderLoad) => Promise<void>;
    /** Gives up a load after one of its later steps has failed. */
    fail: (load: FolderLoad, reason: unknown) => void;
    update: (change: (photos: model.Photo[]) => model.Photo[]) => void;
}

/**
 * Holds the open folder. Photos arrive in batches during a scan, and thumbnails
 * and video lengths later still, so they are collected in a ref as well: the
 * steps of a load read them before React has drawn them.
 *
 * onSwitch is called when the list changes over to the photos of a new load, in
 * the same update, so that no key can act on a photo of the previous list.
 */
export function useFolder(onSwitch?: (photos: model.Photo[], again: boolean) => void): Folder {
    const [dir, setDir] = useState('');
    const [photos, setPhotos] = useState<model.Photo[]>([]);
    const [photosDir, setPhotosDir] = useState('');
    const [loading, setLoading] = useState(false);
    const [thumbProgress, setThumbProgress] = useState<ThumbProgress | null>(null);
    const [unreadable, setUnreadable] = useState(0);
    const [videoToolsMissing, setVideoToolsMissing] = useState(false);

    // Streaming scan: accumulate batches in ref, flush to state via rAF
    const scanPhotosRef = useRef<model.Photo[]>([]);
    const scanRafRef = useRef<number>(0);
    // Counts folder loads. A load that is no longer the newest must not touch the state.
    const loadSeqRef = useRef(0);
    // The folder whose photos are on screen, and whether the load reads it again.
    const shownDirRef = useRef('');
    const againRef = useRef(false);
    const switchedSeqRef = useRef(0);
    const thumbSeqRef = useRef(0);
    // The listeners that start with a folder load or its thumbnails. Each is removed
    // through the function EventsOn returned, which leaves other listeners alone.
    const scanOffRef = useRef<(() => void) | null>(null);
    const videoLengthsOffRef = useRef<(() => void) | null>(null);
    const thumbProgressOffRef = useRef<(() => void) | null>(null);

    const stopScan = useCallback(() => {
        scanOffRef.current?.();
        scanOffRef.current = null;
        if (scanRafRef.current) {
            cancelAnimationFrame(scanRafRef.current);
            scanRafRef.current = 0;
        }
    }, []);
    const stopVideoLengths = useCallback(() => {
        videoLengthsOffRef.current?.();
        videoLengthsOffRef.current = null;
    }, []);
    const stopThumbProgress = useCallback(() => {
        thumbProgressOffRef.current?.();
        thumbProgressOffRef.current = null;
    }, []);
    useEffect(() => () => {
        stopScan();
        stopVideoLengths();
        stopThumbProgress();
    }, [stopScan, stopVideoLengths, stopThumbProgress]);

    // The list and the collected photos always change together.
    const update = useCallback((change: (list: model.Photo[]) => model.Photo[]) => {
        scanPhotosRef.current = change(scanPhotosRef.current);
        setPhotos(change);
    }, []);

    // Shows the photos collected for a folder.
    const show = useCallback((from: string) => {
        shownDirRef.current = from;
        setPhotosDir(from);
        setPhotos([...scanPhotosRef.current]);
        if (switchedSeqRef.current === loadSeqRef.current) return;
        // An empty list so far: a later batch still has to choose the first photo.
        if (scanPhotosRef.current.length > 0) switchedSeqRef.current = loadSeqRef.current;
        onSwitch?.(scanPhotosRef.current, againRef.current);
    }, [onSwitch]);

    const appendBatch = (batch: model.Photo[], from: string, showNow: boolean) => {
        if (!batch || batch.length === 0) return;
        // Wails events deliver raw objects — wrap them as Photo instances
        const wrapped = batch.map(p => model.Photo.createFrom(p));
        scanPhotosRef.current = [...scanPhotosRef.current, ...wrapped];
        if (showNow && !scanRafRef.current) {
            scanRafRef.current = requestAnimationFrame(() => {
                show(from);
                scanRafRef.current = 0;
            });
        }
    };

    const listenForVideoLengths = () => {
        stopVideoLengths();
        const offReady = EventsOn('video-duration-ready', (data: any) => {
            const { path, duration } = data;
            update(list => list.map(p =>
                p.Path === path ? model.Photo.createFrom({ ...p, Duration: duration }) : p
            ));
        });
        const offComplete = EventsOn('video-duration-complete', stopVideoLengths);
        videoLengthsOffRef.current = () => { offReady(); offComplete(); };
    };

    // Creates the thumbnails of the open folder and shows them. A newer call replaces an
    // older one, in the backend too, so it has to include what the older one had left.
    const loadThumbnails = async (missing: model.Photo[]) => {
        const folder = loadSeqRef.current;
        const seq = ++thumbSeqRef.current;
        const isNewest = () => folder === loadSeqRef.current && seq === thumbSeqRef.current;

        stopThumbProgress();
        thumbProgressOffRef.current = EventsOn('thumb-progress', (data: ThumbProgress) => {
            if (isNewest()) setThumbProgress(data);
        });
        try {
            const thumbPhotos = await PreloadThumbnailsForPhotos(missing);
            // Thumbnails of a replaced call are still good, unless another folder is open.
            if (folder === loadSeqRef.current && thumbPhotos && thumbPhotos.length > 0) {
                // Take only the thumbnails. The list may have changed meanwhile: video
                // lengths, trims, the order, or another folder.
                const thumbs = new Map(thumbPhotos.map(p => [p.Path, p.ThumbnailPath]));
                update(list => list.map(p =>
                    thumbs.get(p.Path) ? model.Photo.createFrom({ ...p, ThumbnailPath: thumbs.get(p.Path) }) : p
                ));
            }
        } catch (e) {
            console.error('[folder] thumbnail preload failed:', e);
        } finally {
            // These belong to the newer call if there is one.
            if (isNewest()) {
                stopThumbProgress();
                setThumbProgress(null);
            }
        }
    };

    // On the first start, FFmpeg is still being downloaded while a folder can be open
    // already. Its videos then have neither a thumbnail nor a length.
    useBackendEvent('ffmpeg-ready', () => {
        listenForVideoLengths();
        const missing = scanPhotosRef.current.filter(p => !p.ThumbnailPath);
        if (missing.length > 0) void loadThumbnails(missing);
    });
    useBackendEvent('ffmpeg-failed', () => setVideoToolsMissing(true));

    const scan = async (next: string): Promise<FolderLoad | null> => {
        stopScan();
        stopVideoLengths();
        setLoading(true);
        setDir(next);
        setThumbProgress(null);
        setUnreadable(0);
        scanPhotosRef.current = [];

        const seq = ++loadSeqRef.current;
        const isStale = () => seq !== loadSeqRef.current;
        // Also unlike the ids of the page before a reload, whose scan may still run.
        const scanId = `${Date.now()}-${seq}`;
        // A folder that is read again stays as it is until its whole list is
        // there: a part of it could lack the current photo, and another would
        // take its place.
        const again = shownDirRef.current === next;
        againRef.current = again;
        let whole = again;

        try {
            // Subscribe to streaming events BEFORE calling ScanDirectory
            // (events fire during the RPC call as batches are found)
            const offBatch = EventsOn('scan-batch', (data: any) => {
                if (data?.scanId !== scanId) return;
                appendBatch(data.photos, next, !whole);
            });
            const offComplete = EventsOn('scan-complete', (data: any) => {
                if (data?.scanId !== scanId) return;
                console.log(`[scan] complete: ${data.total} photos`);
                if (data.unreadable > 0) setUnreadable(data.unreadable);
            });
            scanOffRef.current = () => { offBatch(); offComplete(); };

            // Phase 1: Quick scan — first batch returns immediately
            const firstBatch = await ScanDirectory(next, scanId);
            if (isStale()) return null;
            whole = false;
            const wrapped = (firstBatch || []).map(p => model.Photo.createFrom(p));

            // Merge first batch into accumulator and flush at once (don't wait for rAF)
            scanPhotosRef.current = [...scanPhotosRef.current, ...wrapped];
            show(next);

            listenForVideoLengths();
            return { dir: next, isStale, photos: () => scanPhotosRef.current };
        } catch (e) {
            // The backend rejects a scan that a newer one has replaced.
            if (isStale()) return null;
            console.error('[folder] scan failed:', e);
            setLoading(false);
            return null;
        }
    };

    const finish = async (load: FolderLoad) => {
        if (load.isStale()) return;
        setLoading(false);
        // Phase 2: Preload thumbnails using already-scanned photos (no re-scan!)
        await loadThumbnails(load.photos());
    };

    const fail = (load: FolderLoad, reason: unknown) => {
        if (load.isStale()) return;
        console.error('[folder] failed to open:', reason);
        setLoading(false);
    };

    return {
        dir, photos, photosDir, loading, thumbProgress, unreadable, videoToolsMissing,
        dismissUnreadable: () => setUnreadable(0),
        dismissVideoToolsMissing: () => setVideoToolsMissing(false),
        scan, finish, fail, update,
    };
}
