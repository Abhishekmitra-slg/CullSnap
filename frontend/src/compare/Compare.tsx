import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, X } from 'lucide-react';
import { GetPhotoAIScore } from '../../wailsjs/go/app/App';
import type { model } from '../../wailsjs/go/models';
import { commandFor, runsOn, type Command } from '../commands';
import { reportError } from '../errorLog';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { isShortcutBlocked } from '../shortcuts';
import { formatCount } from '../numbers';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { MIDDLE, panCenter, type Point, type Size } from '../zoom';
import { firstPlaces, losers, nextCandidate, originalsFor, type Marked } from './rules';
import { ComparePane, type PaneGeometry } from './ComparePane';
import styles from './Compare.module.css';

// The width that face boxes are measured in (ThumbCache).
const THUMB_WIDTH = 300;
// The part of a view that one Shift+arrow press moves across.
const KEY_STEP = 0.15;
// The strip holds this many candidates around the focused one, so that a
// selection of thousands stays light. The arrow keys reach all of them.
const STRIP = 24;
const STRIP_BEFORE = 8;

/** What Compare adds while it goes through the groups of similar shots. */
export interface Review {
    /** Such as "Group 3 of 58". */
    position: string;
    /** The photos that stay when the others are moved. */
    kept: ReadonlySet<string>;
    /** Why the search would keep a photo, for the one it suggests. */
    suggested: ReadonlyMap<string, string>;
    /** How many shots of all groups a move would take. */
    moving: number;
    onStep: (by: 1 | -1) => void;
    onKeep: (path: string) => void;
    onMove: () => void;
}

export interface CompareProps {
    review?: Review;
    /** The photos to compare, in order. */
    candidates: model.Photo[];
    /** The one that has the focus at first. */
    start: string;
    marks: Marked;
    sizes: ReadonlyMap<string, Size>;
    /** The background behind the photos. */
    canvas: string;
    onPick: (path: string) => void;
    onReject: (path: string) => void;
    onUnflag: (path: string) => void;
    onRate: (path: string, stars: number) => void;
    onClearRating: (path: string) => void;
    /** Picks the winner and rejects the losers, as one step. */
    onWin: (winner: string, losers: string[]) => void;
    onUndo: () => void;
    onRedo: () => void;
    /** Says which photo has the focus, for the inspector. */
    onFocus: (path: string) => void;
    /** Goes back; focused is the photo that had the focus. */
    onClose: (focused: string) => void;
}

interface Face {
    cluster?: number;
    area: number;
    /** In parts of the photo's width. */
    x: number;
    y: number;
}

async function facesOf(path: string): Promise<Face[]> {
    const detections = (await GetPhotoAIScore(path))?.detections ?? [];
    return detections.map(f => ({
        cluster: f.clusterId,
        area: f.bboxW * f.bboxH,
        x: (f.bboxX + f.bboxW / 2) / THUMB_WIDTH,
        y: (f.bboxY + f.bboxH / 2) / THUMB_WIDTH,
    }));
}

/**
 * Two to six photos side by side, zoomed together, to decide which one stays.
 * It takes the keys of the main screen while it is open (data-takes-keys).
 */
export function Compare(props: CompareProps) {
    const { candidates, marks, sizes } = props;
    const paths = candidates.map(p => p.Path);
    const [held, setPlaces] = useState(() => firstPlaces(paths, props.start));
    const [focus, setFocus] = useState(() => Math.max(held.indexOf(props.start), 0));
    const [actualSize, setActualSize] = useState(false);
    const [center, setCenter] = useState<Point>(MIDDLE);
    // How far a pane is off the others, after an Alt drag or for its own face.
    const [offsets, setOffsets] = useState<ReadonlyMap<string, Point>>(new Map());
    const geometry = useRef(new Map<string, PaneGeometry>());
    const face = useRef({ path: '', index: -1 });
    // Counts what makes an answer about faces come too late.
    const asked = useRef(0);
    const section = useRef<HTMLElement>(null);

    // A photo that has left the folder leaves its place.
    const byPath = new Map(candidates.map(p => [p.Path, p]));
    const places = held.filter(path => byPath.has(path));
    const focused = places[Math.min(focus, places.length - 1)] ?? '';

    useEffect(() => section.current?.focus({ preventScroll: true }), []);
    const { onClose } = props;
    const empty = places.length === 0;
    useEffect(() => { if (empty) onClose(''); }, [empty, onClose]);

    const { onFocus } = props;
    const placed = places.join('\n');
    useEffect(() => { asked.current++; }, [focused, placed]);
    useEffect(() => onFocus(focused), [focused, onFocus]);

    const focusPath = (path: string) => setFocus(places.indexOf(path));
    const offsetOf = (path: string) => offsets.get(path) ?? { x: 0, y: 0 };
    const centerOf = (path: string) => {
        const offset = offsetOf(path);
        return { x: center.x + offset.x, y: center.y + offset.y };
    };
    const fit = () => {
        asked.current++;
        setActualSize(false);
        setOffsets(new Map());
    };
    // Several moves can arrive before the next draw, so each builds on the last.
    const pan = (path: string, dx: number, dy: number, alone: boolean) => {
        const pane = geometry.current.get(path);
        if (!actualSize || !pane) return;
        const move = (from: Point) => panCenter(from, dx, dy, pane.full, pane.view);
        if (alone) {
            setOffsets(all => {
                const offset = all.get(path) ?? { x: 0, y: 0 };
                const to = move({ x: center.x + offset.x, y: center.y + offset.y });
                return new Map(all).set(path, { x: to.x - center.x, y: to.y - center.y });
            });
            return;
        }
        const offset = offsetOf(path);
        setCenter(from => {
            const to = move({ x: from.x + offset.x, y: from.y + offset.y });
            return { x: to.x - offset.x, y: to.y - offset.y };
        });
    };
    const onGeometry = useCallback((path: string, pane: PaneGeometry | null) => {
        if (pane) geometry.current.set(path, pane);
        else geometry.current.delete(path);
    }, []);

    // F: every pane on the face of the same person, else on its own largest face.
    const nextFace = async () => {
        const shown = [...places];
        const request = ++asked.current;
        const found = await Promise.all(shown.map(facesOf));
        if (request !== asked.current) return;
        const own = found[shown.indexOf(focused)] ?? [];
        if (own.length === 0) return;
        const index = face.current.path === focused ? (face.current.index + 1) % own.length : 0;
        face.current = { path: focused, index };
        const chosen = own[index];
        const points = shown.map((path, i) => {
            const match = found[i].find(f => !!chosen.cluster && f.cluster === chosen.cluster)
                ?? [...found[i]].sort((a, b) => b.area - a.area)[0];
            const size = sizes.get(path);
            const aspect = size ? size.width / size.height : 1;
            return [path, match ? { x: match.x, y: match.y * aspect } : undefined] as const;
        });
        const middle = points.find(([path]) => path === focused)![1]!;
        setCenter(middle);
        setOffsets(new Map(points.flatMap(([path, point]) =>
            point ? [[path, { x: point.x - middle.x, y: point.y - middle.y }] as const] : [])));
        setActualSize(true);
    };

    const step = (by: 1 | -1) => setFocus(Math.max(0, Math.min(places.length - 1, places.indexOf(focused) + by)));
    const swap = (by: 1 | -1) => {
        const next = nextCandidate(paths, places, focused, by);
        setPlaces(places.map(p => p === focused ? next : p));
    };
    const win = () => props.onWin(focused, losers(places, focused, marks));

    const run = (command: Command) => {
        const [group, what, extra] = command.id.split('.');
        switch (command.id) {
        case 'photo.pick': return props.onPick(focused);
        case 'photo.reject': return props.onReject(focused);
        case 'photo.unflag': return props.onUnflag(focused);
        case 'photo.pick.next': props.onPick(focused); return step(1);
        case 'photo.reject.next': props.onReject(focused); return step(1);
        case 'photo.stars.0': return props.onClearRating(focused);
        case 'edit.undo': return props.onUndo();
        case 'edit.redo': return props.onRedo();
        case 'go.left': return step(-1);
        case 'go.right': return step(1);
        case 'go.up': return swap(-1);
        case 'go.down': return swap(1);
        case 'go.open': return win();
        case 'go.back':
        case 'view.compare': return props.onClose(focused);
        case 'view.zoom': return actualSize ? fit() : setActualSize(true);
        case 'view.zoom.end': return fit();
        case 'view.face': return void nextFace().catch((e: unknown) => reportError('compare faces', e));
        case 'compare.keep': return props.review?.onKeep(focused);
        case 'compare.next': return props.review?.onStep(1);
        case 'compare.previous': return props.review?.onStep(-1);
        }
        if (group === 'photo' && what === 'stars') {
            props.onRate(focused, Number(extra));
            if (command.id.endsWith('.next')) step(1);
        }
        const pane = geometry.current.get(focused);
        if (group === 'view' && what === 'pan' && pane) {
            const way: Record<string, Point> = { left: { x: -1, y: 0 }, right: { x: 1, y: 0 }, up: { x: 0, y: -1 }, down: { x: 0, y: 1 } };
            pan(focused, way[extra].x * pane.view.width * KEY_STEP, way[extra].y * pane.view.height * KEY_STEP, false);
        }
    };

    const onKeyDown = useEffectEvent((e: KeyboardEvent) => {
        // At 100% the keys of the zoom go first, as in the large view.
        const command = (actualSize ? commandFor(e, c => c.zoom === 'zoomed') : undefined)
            ?? commandFor(e, c => c.zoom === 'zoomable' || (!c.zoom && (!!c.run || c.id.startsWith('compare.'))));
        if (!command) return;
        const chord = !!command.keys?.[0].startsWith('mod+');
        if (isShortcutBlocked(e, { withModifier: chord, overPages: true })) return;
        // The command box and the sheet of keys are the main screen's to open.
        if (command.overPages) return;
        // Enter belongs to whatever else has the focus: a button, a pane divider.
        if (command.id === 'go.open' && e.target instanceof Element && e.target !== document.body
            && (!section.current?.contains(e.target) || e.target.closest('button'))) return;
        if (chord || e.key.startsWith('Arrow')) e.preventDefault();
        if (runsOn(command, e)) run(command);
    });
    useEffect(() => {
        const handler = (e: KeyboardEvent) => onKeyDown(e);
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, []);

    const originals = originalsFor(places, focused, path => {
        const size = sizes.get(path);
        return size ? size.width * size.height : 0;
    });
    const focusedPhoto = byPath.get(focused);
    const stripFrom = Math.max(0, Math.min(paths.indexOf(focused) - STRIP_BEFORE, paths.length - STRIP));

    return (
        <section ref={section} className={styles.compare} aria-label="Compare" tabIndex={-1} data-takes-keys data-guide="compare" data-canvas={props.canvas}>
            <div className={styles.head}>
                <h2>Compare</h2>
                {props.review && (
                    <>
                        <IconButton label="Previous group" shortcut="shift+n" icon={<ChevronLeft size={16} strokeWidth={1.5} />} onClick={() => props.review?.onStep(-1)} />
                        <span role="status">{props.review.position}</span>
                        <IconButton label="Next group" shortcut="n" icon={<ChevronRight size={16} strokeWidth={1.5} />} onClick={() => props.review?.onStep(1)} />
                    </>
                )}
                <p>Enter picks the focused photo and rejects the others without a mark.{props.review && ' K keeps a photo or not.'} Esc goes back.</p>
                {props.review && (
                    <Button size="small" disabled={props.review.moving === 0} onClick={props.review.onMove}>
                        Move {formatCount(props.review.moving)} similar {props.review.moving === 1 ? 'shot' : 'shots'}…
                    </Button>
                )}
                <IconButton label="Close Compare" icon={<X size={16} strokeWidth={1.5} />} onClick={() => props.onClose(focused)} />
            </div>
            <span className={styles.unseen} role="status">
                {focusedPhoto && `${baseName(focused)}, ${places.indexOf(focused) + 1} of ${places.length}`}
            </span>
            <div className={styles.panes} data-count={places.length} data-canvas-here>
                {places.map(path => (
                    <ComparePane
                        key={path}
                        photo={byPath.get(path)!}
                        size={sizes.get(path)}
                        focused={path === focused}
                        picked={marks.picked.has(path)}
                        rejected={marks.rejected.has(path)}
                        rating={marks.ratings[path] || 0}
                        kept={!!props.review?.kept.has(path)}
                        suggested={props.review?.suggested.get(path)}
                        actualSize={actualSize}
                        center={centerOf(path)}
                        // A photo of unknown size could be huge, so only the focused one is loaded.
                        original={sizes.has(path) ? originals.has(path) : path === focused}
                        onFocus={focusPath}
                        onPan={pan}
                        onGeometry={onGeometry}
                    />
                ))}
            </div>
            {candidates.length > places.length && (
                <div className={styles.strip} role="group" aria-label="Other photos to compare">
                    {candidates.slice(stripFrom, stripFrom + STRIP).map(photo => (
                        <button
                            type="button"
                            key={photo.Path}
                            className={`${styles.candidate} ${places.includes(photo.Path) ? styles.placed : ''}`}
                            aria-label={`Compare ${baseName(photo.Path)}`}
                            aria-pressed={places.includes(photo.Path)}
                            onClick={() => {
                                if (places.includes(photo.Path)) focusPath(photo.Path);
                                else setPlaces(places.map(p => p === focused ? photo.Path : p));
                                // The keys are the view's again.
                                section.current?.focus({ preventScroll: true });
                            }}
                        >
                            <img src={mediaURL(photo.ThumbnailPath || photo.Path)} alt="" draggable={false} />
                        </button>
                    ))}
                </div>
            )}
        </section>
    );
}
