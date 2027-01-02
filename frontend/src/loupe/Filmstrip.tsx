import { useCallback, useLayoutEffect, useRef } from 'react';
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual';
import type {Photo} from '../backend';
import { GridCell, type ClickKind } from '../grid/GridCell';
import type { StackCell } from '../stacks';
import type { CellSuggestion } from '../review/rows';
import { useFocusFollows } from '../grid/useFocusFollows';
import { Button } from '../ui/Button/Button';
import styles from './Filmstrip.module.css';

// With the line of stars below the picture the strip is 84 px high.
const CELL = 84;
const PICTURE = 52;
const GAP = 4;

export interface FilmstripProps {
    photos: Photo[];
    picked: ReadonlySet<string>;
    rejected: ReadonlySet<string>;
    exported: ReadonlySet<string>;
    ratings: Record<string, number>;
    starNotes?: ReadonlyMap<string, string>;
    raws?: ReadonlyMap<string, string>;
    stacks?: ReadonlyMap<string, StackCell>;
    onToggleStack?: (path: string) => void;
    scores?: Record<string, { score: number }>;
    suggestions?: ReadonlyMap<string, CellSuggestion>;
    currentPath: string;
    /** Set while two or more photos are selected. */
    multiSelected?: ReadonlySet<string>;
    onPhotoClick: (photo: Photo, how: ClickKind) => void;
    onRate: (path: string, stars: number) => void;
    /** Why there is nothing to show. */
    emptyText?: string;
    emptyAction?: { label: string; onClick: () => void };
}

/**
 * The photos in one row below the large one, for when the grid would take too
 * much of its room. The current photo is kept in the middle, without smooth
 * scrolling, which would lag behind a held arrow key.
 */
export function Filmstrip(props: FilmstripProps) {
    const { photos, currentPath, multiSelected } = props;
    const scrollRef = useRef<HTMLDivElement>(null);
    // The same functions every time, so that a mark draws one cell again.
    const latest = useRef(props);
    useLayoutEffect(() => { latest.current = props; });
    const onClick = useCallback((photo: Photo, how: ClickKind) => latest.current.onPhotoClick(photo, how), []);
    const onRate = useCallback((path: string, stars: number) => latest.current.onRate(path, stars), []);
    const onToggleStack = useCallback((path: string) => latest.current.onToggleStack?.(path), []);
    // A double click shows the photo large, which it already is.
    const onOpen = useCallback(() => {}, []);

    const currentIndex = photos.findIndex(p => p.Path === currentPath);
    const rangeExtractor = useCallback((range: Range) => {
        const drawn = defaultRangeExtractor(range);
        if (currentIndex < 0 || drawn.includes(currentIndex)) return drawn;
        return [...drawn, currentIndex].sort((a, b) => a - b);
    }, [currentIndex]);
    const virtualizer = useVirtualizer({
        horizontal: true,
        count: photos.length,
        getScrollElement: () => scrollRef.current,
        estimateSize: () => CELL + GAP,
        overscan: 3,
        rangeExtractor,
    });
    // Not for photos that a scan adds at the end: those move neither.
    useLayoutEffect(() => {
        if (currentIndex >= 0) virtualizer.scrollToIndex(currentIndex, { align: 'center' });
    }, [currentIndex, currentPath, virtualizer]);
    const canvasRef = useRef<HTMLDivElement>(null);
    const focus = useFocusFollows(canvasRef, currentIndex, 1);

    if (photos.length === 0) {
        return (
            <div className={`${styles.strip} ${styles.empty}`}>
                <span>{props.emptyText ?? 'No photos loaded'}</span>
                {props.emptyAction && <Button size="small" onClick={props.emptyAction.onClick}>{props.emptyAction.label}</Button>}
            </div>
        );
    }

    return (
        <div ref={scrollRef} className={styles.strip}>
            <div ref={canvasRef} {...focus} role="grid" aria-label="Photos" aria-multiselectable="true" aria-rowcount={1} aria-colcount={photos.length}
                className={styles.track} style={{ width: virtualizer.getTotalSize() }}>
                <div role="row" aria-rowindex={1}>
                    {virtualizer.getVirtualItems().map(item => {
                        const photo = photos[item.index];
                        return (
                            <div key={photo.Path} role="presentation" className={styles.slot} style={{ transform: `translateX(${item.start}px)` }}>
                                <GridCell
                                    photo={photo}
                                    index={item.index}
                                    total={photos.length}
                                    column={item.index}
                                    width={CELL}
                                    picture={PICTURE}
                                    current={item.index === currentIndex}
                                    tabStop={item.index === Math.max(currentIndex, 0)}
                                    selected={multiSelected?.has(photo.Path) ?? false}
                                    selecting={multiSelected !== undefined}
                                    picked={props.picked.has(photo.Path)}
                                    rejected={props.rejected.has(photo.Path)}
                                    exported={props.exported.has(photo.Path)}
                                    rating={props.ratings[photo.Path] || 0}
                                    starNote={props.starNotes?.get(photo.Path)}
                                    score={props.scores?.[photo.Path]?.score}
                                    suggestion={props.suggestions?.get(photo.Path)}
                                    stackOpen={props.stacks?.get(photo.Path)?.open}
                                    stackCount={props.stacks?.get(photo.Path)?.count}
                                    pairedWith={props.raws?.has(photo.Path) ? (/\.hei[cf]$/i.test(photo.Path) ? 'HEIC' : 'JPEG') : undefined}
                                    scrolling={virtualizer.isScrolling}
                                    onClick={onClick}
                                    onOpen={onOpen}
                                    onRate={onRate}
                                    onToggleStack={onToggleStack}
                                />
                            </div>
                        );
                    })}
                </div>
            </div>
        </div>
    );
}
