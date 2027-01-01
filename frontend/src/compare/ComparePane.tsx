import { useEffect, useRef, useState } from 'react';
import { Check, Star, X } from 'lucide-react';
import type { model } from '../../wailsjs/go/models';
import { originalURL, ORIGINAL_MS, screenURL, useRested } from '../loupe/usePictures';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { zoomBox, type Point, type Size } from '../zoom';
import styles from './Compare.module.css';

// A press that moves farther than this is a drag and not a click.
const CLICK_SLOP = 4;

/** What a pane can be panned by: the size of its photo at 100% and of its view. */
export interface PaneGeometry {
    full: Size;
    view: Size;
}

export interface ComparePaneProps {
    photo: model.Photo;
    size: Size | undefined;
    focused: boolean;
    picked: boolean;
    rejected: boolean;
    rating: number;
    /** In a review of similar shots, whether this one stays. */
    kept: boolean;
    /** Why the search for similar shots would keep this photo. */
    suggested?: string;
    actualSize: boolean;
    center: Point;
    /** Whether this pane may load the original file, which takes much memory. */
    original: boolean;
    onFocus: (path: string) => void;
    /** A drag, in screen pixels the photo moved by. alone is for Alt: only this pane. */
    onPan: (path: string, dx: number, dy: number, alone: boolean) => void;
    onGeometry: (path: string, geometry: PaneGeometry | null) => void;
}

/** One photo of Compare, with its marks. */
export function ComparePane(props: ComparePaneProps) {
    const { photo, size, focused, actualSize, center, original, onGeometry } = props;
    const [view, setView] = useState<Size>({ width: 0, height: 0 });
    const [element, setElement] = useState<HTMLDivElement | null>(null);
    // For a photo whose size is not read yet, that of its original says it.
    const [loaded, setLoaded] = useState<Size | null>(null);
    const drag = useRef<{ id: number; x: number; y: number; moved: boolean } | null>(null);
    const natural = size ?? loaded;
    // The screen picture can fail where the original works.
    const [failed, setFailed] = useState(false);
    // No original is asked for while photos change places or the focus moves fast.
    const rested = useRested(original ? photo.Path : '', ORIGINAL_MS) && original;

    useEffect(() => {
        if (!element) return;
        const measure = () => setView({ width: element.clientWidth, height: element.clientHeight });
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        measure();
        return () => observer.disconnect();
    }, [element]);

    const { zoomed, full, box } = zoomBox(natural, view, actualSize, center, window.devicePixelRatio);
    const fullWidth = full?.width ?? 0;
    const fullHeight = full?.height ?? 0;
    useEffect(() => {
        onGeometry(photo.Path, fullWidth > 0 ? { full: { width: fullWidth, height: fullHeight }, view } : null);
        return () => onGeometry(photo.Path, null);
    }, [photo.Path, fullWidth, fullHeight, view, onGeometry]);

    const place = box ? { left: box.left, top: box.top, width: box.width, height: box.height } : undefined;
    const wantOriginal = rested && (!size || zoomed || failed);
    // The screen picture has at most 2,560 pixels along its long edge.
    const preview = zoomed && !original && natural !== null && Math.max(natural.width, natural.height) > 2560;
    // Until there is a size to place them by, pictures fill the pane.
    const picture = box ? styles.picture : `${styles.picture} ${styles.fill}`;

    const state = [
        props.suggested && `suggested: ${props.suggested.toLowerCase()}`, props.kept && 'kept', props.picked && 'picked', props.rejected && 'rejected',
        props.rating > 0 && (props.rating === 1 ? '1 star' : `${props.rating} stars`),
    ].filter(Boolean).join(', ');

    return (
        <div
            role="group"
            aria-label={[baseName(photo.Path), state].filter(Boolean).join(', ')}
            aria-current={focused || undefined}
            className={`${styles.pane} ${focused ? styles.focused : ''} ${props.rejected ? styles.rejected : ''}`}
        >
            <div
                ref={setElement}
                className={styles.view}
                data-zoomed={zoomed || undefined}
                {...{
                    onPointerDown: (e: React.PointerEvent) => {
                        if (e.button !== 0) return;
                        e.currentTarget.setPointerCapture?.(e.pointerId);
                        drag.current = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
                        props.onFocus(photo.Path);
                    },
                    onPointerMove: (e: React.PointerEvent) => {
                        const d = drag.current;
                        if (!d || d.id !== e.pointerId) return;
                        const dx = e.clientX - d.x;
                        const dy = e.clientY - d.y;
                        if (!d.moved && Math.hypot(dx, dy) <= CLICK_SLOP) return;
                        drag.current = { ...d, x: e.clientX, y: e.clientY, moved: true };
                        props.onPan(photo.Path, -dx, -dy, e.altKey);
                    },
                    onPointerUp: () => { drag.current = null; },
                    onPointerCancel: () => { drag.current = null; },
                    onWheel: (e: React.WheelEvent) => props.onPan(photo.Path, e.deltaX, e.deltaY, e.altKey),
                }}
            >
                {/* The thumbnail stands behind until a sharper picture is there. */}
                {photo.ThumbnailPath && <img className={picture} style={place} src={mediaURL(photo.ThumbnailPath)} alt={size && !failed ? '' : baseName(photo.Path)} draggable={false} />}
                {size && !failed && <img className={picture} style={place} src={screenURL(photo)} alt={baseName(photo.Path)} draggable={false} onError={() => setFailed(true)} />}
                {wantOriginal && <img className={picture} style={place} src={originalURL(photo)} alt="" draggable={false}
                    onLoad={e => {
                        const { naturalWidth: width, naturalHeight: height } = e.currentTarget;
                        if (!size && width > 0 && height > 0) setLoaded({ width, height });
                    }} />}
            </div>
            <div className={styles.line} aria-hidden="true">
                {props.suggested && <span className={styles.suggested}>Suggested · {props.suggested}</span>}
                {props.kept && <span className={styles.kept}>Kept</span>}
                {props.picked && <span className={`${styles.flag} ${styles.pick}`}><Check size={12} strokeWidth={3} /></span>}
                {props.rejected && <span className={`${styles.flag} ${styles.reject}`}><X size={12} strokeWidth={3} /></span>}
                {props.rating > 0 && (
                    <span className={styles.stars}>{Array.from({ length: props.rating }, (_, i) => <Star key={i} size={12} fill="currentColor" />)}</span>
                )}
                <span className={styles.name}>{baseName(photo.Path)}</span>
                {preview && <span className={styles.preview}>{size ? 'Screen size' : 'Thumbnail'}, not 100%</span>}
            </div>
        </div>
    );
}
