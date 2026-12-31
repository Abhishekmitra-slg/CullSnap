import { Check, Star, Upload, Users } from 'lucide-react';
import { model } from '../../wailsjs/go/models';
import { useRef, useCallback, useState, useEffect } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { Thumbnail } from './Thumbnail';
import { PANES_SETTLED } from '../shell/Shell';
import { Button } from '../ui/Button/Button';

/** What a click on a cell asks for. */
export type ClickKind = 'only' | 'range' | 'add';

function clickKind(e: React.MouseEvent): ClickKind {
    if (e.shiftKey) return 'range';
    return e.metaKey || e.ctrlKey ? 'add' : 'only';
}

interface GridProps {
    photos: model.Photo[];
    duplicateGroups?: model.Photo[][];
    selectedPaths: Set<string>;
    exportedPaths: Set<string>;
    activePhotoPath: string;
    /** 'range' for a Shift click, 'add' for a Cmd or Ctrl click. */
    onPhotoClick: (photo: model.Photo, how: ClickKind) => void;
    /** Set while two or more photos are selected. */
    multiSelected?: ReadonlySet<string>;
    /** A double click, which looks at the photo large. */
    onPhotoOpen?: (photo: model.Photo) => void;
    /** Why there is nothing to show, if a folder is open. */
    emptyText?: string;
    /** Offered while there is no folder. */
    onOpenFolder?: () => void;
    ratings: Record<string, number>;
    onRatingChange: (path: string, rating: number) => void;
    onColumnsChange?: (cols: number) => void;
    aiScores?: Record<string, { score: number; faceCount: number }>;
}

// The padding of .grid-panel, which a ResizeObserver leaves out.
const GRID_PADDING = 10;

function chunk<T>(arr: T[], size: number): T[][] {
    const result: T[][] = [];
    for (let i = 0; i < arr.length; i += size) {
        result.push(arr.slice(i, i + size));
    }
    return result;
}

export function Grid({
    photos,
    duplicateGroups,
    selectedPaths,
    exportedPaths,
    activePhotoPath,
    onPhotoClick,
    multiSelected,
    onPhotoOpen,
    emptyText,
    onOpenFolder,
    ratings,
    onRatingChange,
    onColumnsChange,
    aiScores,
}: GridProps) {
    const parentRef = useRef<HTMLDivElement>(null);

    const [containerWidth, setContainerWidth] = useState(800);

    // The list is not there while there is nothing to show, so it is watched once it is.
    const hasList = photos.length > 0 || (duplicateGroups?.length ?? 0) > 0;
    useEffect(() => {
        const list = parentRef.current;
        if (!list) return;
        // While a divider is dragged the cells keep their size, so that nothing renders.
        const observer = new ResizeObserver(entries => {
            if (list.closest('[data-resizing]')) return;
            for (const entry of entries) {
                setContainerWidth(entry.contentRect.width);
            }
        });
        observer.observe(list);
        const settled = () => setContainerWidth(list.clientWidth - 2 * GRID_PADDING);
        window.addEventListener(PANES_SETTLED, settled);
        return () => {
            observer.disconnect();
            window.removeEventListener(PANES_SETTLED, settled);
        };
    }, [hasList]);

    const CARD_WIDTH = 168; // 160px card + 8px gap
    const CARD_HEIGHT = 176; // 160px card + 16px gap
    const columns = Math.max(1, Math.floor(containerWidth / CARD_WIDTH));
    const rows = chunk(photos, columns);
    // A single column can be wider than a card is meant to be, and its cards taller.
    const cardWidth = Math.floor((containerWidth - 8 * (columns - 1)) / columns);
    const rowHeight = Math.max(CARD_HEIGHT, Math.ceil(cardWidth * 0.75) + 16);

    useEffect(() => {
        if (onColumnsChange) {
            onColumnsChange(columns);
        }
    }, [columns, onColumnsChange]);

    const rowVirtualizer = useVirtualizer({
        count: rows.length,
        getScrollElement: () => parentRef.current,
        estimateSize: () => rowHeight,
        overscan: 3,
    });
    useEffect(() => rowVirtualizer.measure(), [rowHeight, rowVirtualizer]);

    useEffect(() => {
        if (!activePhotoPath) return;
        const idx = photos.findIndex(p => p.Path === activePhotoPath);
        if (idx === -1) return;
        const rowIndex = Math.floor(idx / columns);
        rowVirtualizer.scrollToIndex(rowIndex, { align: 'auto' });
    }, [columns, activePhotoPath, photos, rowVirtualizer]);

    const handleStarClick = useCallback((e: React.MouseEvent, path: string, star: number) => {
        e.stopPropagation();
        const current = ratings[path] || 0;
        onRatingChange(path, current === star ? 0 : star);
    }, [ratings, onRatingChange]);

    if (photos.length === 0 && (!duplicateGroups || duplicateGroups.length === 0)) {
        return (
            <div className="grid-panel" style={{ display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                <div style={{ textAlign: 'center', color: 'var(--color-text-3)' }}>
                    <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" style={{ opacity: 0.4 }}>
                        <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                    </svg>
                    {emptyText ? (
                        <p style={{ marginTop: 12, fontSize: 'var(--font-13)' }}>{emptyText}</p>
                    ) : (
                        <>
                            <p style={{ marginTop: 12, fontSize: 'var(--font-13)' }}>No photos loaded</p>
                            <p style={{ fontSize: 'var(--font-12)', marginTop: 4 }}>Open a folder to begin culling</p>
                        </>
                    )}
                    {onOpenFolder && (
                        <div style={{ marginTop: 12 }}>
                            <Button kind="primary" onClick={onOpenFolder}>Open Folder</Button>
                        </div>
                    )}
                </div>
            </div>
        );
    }

    return (
        <div className="grid-panel" ref={parentRef} style={{ overflowY: 'auto' }}>
            <div
                style={{
                    height: `${rowVirtualizer.getTotalSize()}px`,
                    width: '100%',
                    position: 'relative',
                }}
            >
                {rowVirtualizer.getVirtualItems().map(virtualRow => {
                    const rowPhotos = rows[virtualRow.index];
                    return (
                        <div
                            key={virtualRow.index}
                            style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: '100%',
                                height: `${virtualRow.size}px`,
                                transform: `translateY(${virtualRow.start}px)`,
                                display: 'flex',
                                gap: 8,
                            }}
                        >
                            {rowPhotos.map((photo) => {
                                const isSelected = selectedPaths.has(photo.Path);
                                const isExported = exportedPaths.has(photo.Path);
                                const isActive = activePhotoPath === photo.Path;
                                const rating = ratings[photo.Path] || 0;
                                const aiScore = aiScores?.[photo.Path];
                                const rawSrc = photo.ThumbnailPath || photo.Path;
                                const imgSrc = mediaURL(rawSrc);

                                return (
                                    <div
                                        id={`thumb-${photo.Path.replace(/[^a-zA-Z0-9]/g, '-')}`}
                                        key={photo.Path}
                                        className={`thumbnail-card ${isSelected ? 'selected' : ''} ${isActive ? 'active' : ''} ${multiSelected?.has(photo.Path) ? 'multi' : ''}`}
                                        aria-current={isActive || undefined}
                                        data-selected={multiSelected?.has(photo.Path) || undefined}
                                        onClick={e => onPhotoClick(photo, clickKind(e))}
                                        onDoubleClick={() => onPhotoOpen?.(photo)}
                                        style={{ flex: `0 0 ${cardWidth}px` }}
                                    >
                                        {isSelected && <div className="badge badge-selected"><Check size={12} /></div>}
                                        {!isSelected && isExported && <div className="badge badge-exported"><Upload size={12} strokeWidth={1.5} aria-hidden="true" /></div>}
                                        {photo.IsVideo && (
                                            <div className="badge badge-video">
                                                <span style={{ fontSize: 'var(--font-11)' }}>
                                                    {Math.floor(photo.Duration / 60)}:{(Math.floor(photo.Duration % 60)).toString().padStart(2, '0')}
                                                </span>
                                            </div>
                                        )}
                                        {photo.isRAW && photo.rawFormat && (
                                            <div className="badge-raw">
                                                {photo.rawFormat}
                                            </div>
                                        )}
                                        {/* AI face count badge */}
                                        {aiScore && aiScore.faceCount > 0 && (
                                            <div className="badge badge-faces" style={{
                                                position: 'absolute', bottom: 8, right: 4,
                                                background: 'var(--color-overlay)', backdropFilter: 'blur(8px)',
                                                borderRadius: 8, padding: '1px 5px',
                                                display: 'flex', alignItems: 'center', gap: 3,
                                                fontSize: 'var(--font-11)', color: 'var(--color-on-overlay)',
                                                opacity: 1,
                                                transition: 'opacity 150ms ease-out',
                                            }}>
                                                <Users size={10} />
                                                {aiScore.faceCount}
                                            </div>
                                        )}
                                        {/* AI score bar */}
                                        {aiScore && (
                                            <div style={{
                                                position: 'absolute', bottom: 0, left: 0, right: 0, height: 3,
                                                background: 'var(--color-overlay)',
                                            }}>
                                                <div style={{
                                                    height: '100%',
                                                    width: `${aiScore.score * 100}%`,
                                                    background: aiScore.score >= 0.8 ? 'var(--color-on-overlay-2)' :
                                                                 aiScore.score >= 0.5 ? 'var(--color-star-on-overlay)' : 'var(--color-reject-on-overlay)',
                                                    borderRadius: '0 1px 1px 0',
                                                    transition: 'width 200ms ease-out',
                                                }} />
                                            </div>
                                        )}
                                        <Thumbnail
                                            src={imgSrc}
                                            alt={baseName(photo.Path)}
                                        />
                                        <div className="star-rating">
                                            {[1, 2, 3, 4, 5].map((star) => (
                                                <Star
                                                    key={star}
                                                    size={18}
                                                    className={`star ${star <= rating ? 'filled' : ''}`}
                                                    fill={star <= rating ? 'currentColor' : 'none'}
                                                    style={star <= rating ? { color: 'var(--color-star-on-overlay)' } : undefined}
                                                    onClick={(e) => handleStarClick(e, photo.Path, star)}
                                                />
                                            ))}
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    );
                })}
            </div>

            {/* Collapsible Duplicates Section */}
            {duplicateGroups && duplicateGroups.length > 0 && (
                <details className="duplicates-section">
                    <summary>
                        Hidden Duplicates ({duplicateGroups.reduce((acc, g) => acc + g.length, 0)})
                    </summary>
                    <div className="photo-grid">
                        {duplicateGroups.flat().map((photo) => {
                            const isActive = activePhotoPath === photo.Path;
                            const rawSrc = photo.ThumbnailPath || photo.Path;
                            const imgSrc = mediaURL(rawSrc);
                            return (
                                <div
                                    id={`thumb-${photo.Path.replace(/[^a-zA-Z0-9]/g, '-')}`}
                                    key={photo.Path}
                                    className={`thumbnail-card ${isActive ? 'active' : ''}`}
                                    onClick={() => onPhotoClick(photo, 'only')}
                                    onDoubleClick={() => onPhotoOpen?.(photo)}
                                    style={{ opacity: 0.55 }}
                                >
                                    <Thumbnail
                                        src={imgSrc}
                                        alt={baseName(photo.Path)}
                                    />
                                </div>
                            );
                        })}
                    </div>
                </details>
            )}
        </div>
    );
}
