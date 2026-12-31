import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual';
import type { model } from '../../wailsjs/go/models';
import { Thumbnail } from '../components/Thumbnail';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { PANES_SETTLED } from '../shell/Shell';
import { Button } from '../ui/Button/Button';
import { GridCell, type ClickKind } from './GridCell';
import styles from './Grid.module.css';
import { arrange, GAP } from './gridLayout';

export type { ClickKind };

export interface PhotoGridProps {
    photos: model.Photo[];
    duplicateGroups?: model.Photo[][];
    picked: ReadonlySet<string>;
    rejected: ReadonlySet<string>;
    exported: ReadonlySet<string>;
    ratings: Record<string, number>;
    /** What to say of a photo whose files have other stars, by path. */
    starNotes?: ReadonlyMap<string, string>;
    /** The RAW file of each photo that stands for two, by path. */
    raws?: ReadonlyMap<string, string>;
    scores?: Record<string, { score: number }>;
    currentPath: string;
    /** Set while two or more photos are selected. */
    multiSelected?: ReadonlySet<string>;
    /** The chosen width of a cell. */
    cellSize: number;
    /** 'range' for a Shift click, 'add' for a Cmd or Ctrl click. */
    onPhotoClick: (photo: model.Photo, how: ClickKind) => void;
    /** A double click, which looks at the photo large. */
    onPhotoOpen?: (photo: model.Photo) => void;
    onRate: (path: string, stars: number) => void;
    onColumnsChange?: (columns: number) => void;
    /** Why there is nothing to show, if a folder is open. */
    emptyText?: string;
    /** What can be done about an empty list. */
    emptyAction?: { label: string; onClick: () => void };
    /** Offered while there is no folder. */
    onOpenFolder?: () => void;
    /** Stays below the photos. */
    footer?: ReactNode;
}

// The padding of .grid-panel, which a ResizeObserver leaves out.
const GRID_PADDING = 10;

// The latest handlers behind functions that never change, so that cells don't draw
// again because their parent did.
function useStableHandlers(props: PhotoGridProps) {
    const latest = useRef(props);
    useLayoutEffect(() => {
        latest.current = props;
    });
    return {
        onClick: useCallback((photo: model.Photo, how: ClickKind) => latest.current.onPhotoClick(photo, how), []),
        onOpen: useCallback((photo: model.Photo) => latest.current.onPhotoOpen?.(photo), []),
        onRate: useCallback((path: string, stars: number) => latest.current.onRate(path, stars), []),
    };
}

/** The photos of a shoot, of which only the rows near the screen are drawn. */
export function PhotoGrid(props: PhotoGridProps) {
    const { photos, duplicateGroups, currentPath, cellSize, onColumnsChange, multiSelected, footer } = props;
    const scrollRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLDivElement>(null);
    const [width, setWidth] = useState(800);
    const handlers = useStableHandlers(props);

    // The list is not there while there is nothing to show, so it is watched once it is.
    const hasList = photos.length > 0 || (duplicateGroups?.length ?? 0) > 0;
    useEffect(() => {
        const list = scrollRef.current;
        if (!list) return;
        // While a divider is dragged the cells keep their size, so that nothing renders.
        const observer = new ResizeObserver(entries => {
            if (list.closest('[data-resizing]')) return;
            for (const entry of entries) setWidth(entry.contentRect.width);
        });
        observer.observe(list);
        const settled = () => setWidth(list.clientWidth - 2 * GRID_PADDING);
        window.addEventListener(PANES_SETTLED, settled);
        return () => {
            observer.disconnect();
            window.removeEventListener(PANES_SETTLED, settled);
        };
    }, [hasList]);

    const { columns, rows, cell, picture, rowHeight } = arrange(width, cellSize, photos.length);
    useEffect(() => onColumnsChange?.(columns), [columns, onColumnsChange]);

    const currentIndex = currentPath ? photos.findIndex(p => p.Path === currentPath) : -1;
    const currentRow = currentIndex < 0 ? -1 : Math.floor(currentIndex / columns);
    // The current cell stays drawn when it is scrolled away, or the focus would be lost.
    const rangeExtractor = useCallback((range: Range) => {
        const drawn = defaultRangeExtractor(range);
        if (currentRow < 0 || drawn.includes(currentRow)) return drawn;
        return [...drawn, currentRow].sort((a, b) => a - b);
    }, [currentRow]);

    const virtualizer = useVirtualizer({
        count: rows,
        getScrollElement: () => scrollRef.current,
        estimateSize: () => rowHeight,
        overscan: 3,
        rangeExtractor,
    });
    useEffect(() => virtualizer.measure(), [rowHeight, virtualizer]);

    // Brings the current photo on screen when it moves or what is shown changes,
    // so that no key marks a photo that can't be seen. A mark changes neither, and
    // photos that a scan adds at the end move nothing: both leave the scroll where
    // the person put it.
    const scrolled = useRef<{ paths: string[]; current: string; row: number; columns: number; rowHeight: number }>(null);
    useEffect(() => {
        const last = scrolled.current;
        const changed = !last || last.paths.some((path, i) => photos[i]?.Path !== path);
        if (!changed && last.paths.length === photos.length && last.current === currentPath
            && last.row === currentRow && last.columns === columns && last.rowHeight === rowHeight) return;
        const onlyAdded = !changed && last.paths.length < photos.length && last.current === currentPath
            && last.row === currentRow && last.columns === columns && last.rowHeight === rowHeight;
        scrolled.current = { paths: photos.map(p => p.Path), current: currentPath ?? '', row: currentRow, columns, rowHeight };
        if (onlyAdded) return;
        if (currentRow >= 0) virtualizer.scrollToIndex(currentRow, { align: 'auto' });
        // The current photo may be among the Hidden Duplicates, below the grid.
        else if (last && changed) virtualizer.scrollToOffset(0);
    });

    // The focus follows the current photo, if the grid has it. A cell that is
    // drawn anew takes the focus with it, so whether the grid had it is noted
    // when it arrives and leaves, not asked afterwards.
    const hasFocus = useRef(false);
    const onFocus = () => { hasFocus.current = true; };
    const onBlur = (e: React.FocusEvent) => {
        const left = e.target;
        queueMicrotask(() => {
            if (left.isConnected && !canvasRef.current?.contains(document.activeElement)) hasFocus.current = false;
        });
    };
    const focused = useRef({ index: -1, columns: 0 });
    useLayoutEffect(() => {
        const moved = focused.current.index !== currentIndex || focused.current.columns !== columns;
        focused.current = { index: currentIndex, columns };
        const canvas = canvasRef.current;
        if (currentIndex < 0 || !canvas || !hasFocus.current) return;
        const lost = document.activeElement === document.body;
        if (!lost && !(moved && canvas.contains(document.activeElement))) return;
        canvas.querySelector<HTMLElement>(`[data-index="${currentIndex}"]`)?.focus({ preventScroll: true });
    });

    if (!hasList) {
        return (
            <div className={`grid-panel ${styles.empty_panel}`}>
                <div className={styles.emptyText}>
                    <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                        <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                    </svg>
                    {props.emptyText ? <p>{props.emptyText}</p> : (
                        <>
                            <p>No photos loaded</p>
                            <p>Open a folder to begin culling</p>
                        </>
                    )}
                    {props.emptyAction && <Button onClick={props.emptyAction.onClick}>{props.emptyAction.label}</Button>}
                    {props.onOpenFolder && <Button kind="primary" onClick={props.onOpenFolder}>Open Folder</Button>}
                </div>
            </div>
        );
    }

    return (
        <>
            <div className="grid-panel" ref={scrollRef}>
                <div
                    ref={canvasRef}
                    onFocus={onFocus}
                    onBlur={onBlur}
                    role="grid"
                    aria-label="Photos"
                    aria-multiselectable="true"
                    aria-rowcount={rows}
                    aria-colcount={columns}
                    className={styles.canvas}
                    style={{ height: virtualizer.getTotalSize() }}
                >
                    {virtualizer.getVirtualItems().map(row => (
                        <div
                            key={row.index}
                            role="row"
                            aria-rowindex={row.index + 1}
                            className={styles.row}
                            style={{ height: row.size - GAP, gap: GAP, transform: `translateY(${row.start}px)` }}
                        >
                            {photos.slice(row.index * columns, (row.index + 1) * columns).map((photo, column) => {
                                const index = row.index * columns + column;
                                return (
                                    <GridCell
                                        key={photo.Path}
                                        photo={photo}
                                        index={index}
                                        total={photos.length}
                                        column={column}
                                        width={cell}
                                        picture={picture}
                                        current={index === currentIndex}
                                        tabStop={index === Math.max(currentIndex, 0)}
                                        selected={multiSelected?.has(photo.Path) ?? false}
                                        selecting={multiSelected !== undefined}
                                        picked={props.picked.has(photo.Path)}
                                        rejected={props.rejected.has(photo.Path)}
                                        exported={props.exported.has(photo.Path)}
                                        rating={props.ratings[photo.Path] || 0}
                                        starNote={props.starNotes?.get(photo.Path)}
                                        score={props.scores?.[photo.Path]?.score}
                                        pairedWith={props.raws?.has(photo.Path) ? (/\.hei[cf]$/i.test(photo.Path) ? 'HEIC' : 'JPEG') : undefined}
                                        scrolling={virtualizer.isScrolling}
                                        {...handlers}
                                    />
                                );
                            })}
                        </div>
                    ))}
                </div>

                {duplicateGroups && duplicateGroups.length > 0 && (
                    <details className="duplicates-section">
                        <summary>
                            Hidden Duplicates ({duplicateGroups.reduce((acc, g) => acc + g.length, 0)})
                        </summary>
                        <div className="photo-grid">
                            {duplicateGroups.flat().map(photo => (
                                <button
                                    type="button"
                                    key={photo.Path}
                                    className={`thumbnail-card ${styles.moved} ${currentPath === photo.Path ? 'active' : ''}`}
                                    onClick={() => props.onPhotoClick(photo, 'only')}
                                    onDoubleClick={() => props.onPhotoOpen?.(photo)}
                                >
                                    <Thumbnail src={mediaURL(photo.ThumbnailPath || photo.Path)} alt={baseName(photo.Path)} />
                                </button>
                            ))}
                        </div>
                    </details>
                )}
            </div>
            {footer}
        </>
    );
}
