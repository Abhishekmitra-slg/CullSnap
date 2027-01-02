import { memo } from 'react';
import { Star, TriangleAlert } from 'lucide-react';
import type {Photo} from '../backend';
import { Thumbnail } from '../components/Thumbnail';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { CellMarks } from './CellMarks';
import styles from './Grid.module.css';
import { NAME_MIN } from './gridLayout';
import { cellWords, type CellSuggestion } from '../review/rows';
import { useLargePicture } from './useLargePicture';

export type ClickKind = 'only' | 'range' | 'add';

export interface GridCellProps {
    photo: Photo;
    /** The place in the shown list, from 0. */
    index: number;
    total: number;
    column: number;
    width: number;
    picture: number;
    current: boolean;
    /** The one cell that Tab reaches. */
    tabStop: boolean;
    /** One of several selected photos. */
    selected: boolean;
    /** Several photos are selected, which the current one need not be among. */
    selecting: boolean;
    picked: boolean;
    rejected: boolean;
    exported: boolean;
    rating: number;
    /** Says that the two files of the photo have other stars. */
    starNote?: string;
    score?: number;
    suggestion?: CellSuggestion;
    /** Set for a photo of a stack of similar shots. */
    stackOpen?: boolean;
    /** On the cell that opens and closes its stack. */
    stackCount?: string;
    onToggleStack?: (path: string) => void;
    /** 'JPEG' or 'HEIC' for a photo that stands for its RAW file too. */
    pairedWith?: string;
    scrolling: boolean;
    onClick: (photo: Photo, how: ClickKind) => void;
    onOpen: (photo: Photo) => void;
    onRate: (path: string, stars: number) => void;
}

function clickKind(e: React.MouseEvent): ClickKind {
    if (e.shiftKey) return 'range';
    return e.metaKey || e.ctrlKey ? 'add' : 'only';
}

// What a screen reader says for the cell.
function cellName(p: GridCellProps): string {
    return [
        baseName(p.photo.Path),
        p.pairedWith && `RAW and ${p.pairedWith}`,
        p.picked && 'picked',
        p.rejected && 'rejected',
        p.exported && 'exported',
        p.rating > 0 && (p.rating === 1 ? '1 star' : `${p.rating} stars`),
        p.starNote,
        p.suggestion && cellWords(p.suggestion),
        p.stackOpen === false && `stack of ${p.stackCount} similar shots`,
        p.stackOpen && 'in an open stack of similar shots',
        // The number on the cell, which the name has to contain.
        p.score !== undefined && p.score > 0 && `AI score ${Math.round(p.score * 100)}`,
        `${(p.index + 1).toLocaleString('en-US')} of ${p.total.toLocaleString('en-US')}`,
    ].filter(Boolean).join(', ');
}

/**
 * One photo of the grid. It is memoised and gets plain values, so that a mark
 * draws one cell again and not all of them.
 */
export const GridCell = memo(function GridCell(props: GridCellProps) {
    const { photo, width, picture, current, selected, picked, rejected, rating } = props;
    // Without a thumbnail the file itself is shown, which is already sharp.
    const large = useLargePicture(photo.IsVideo || !photo.ThumbnailPath ? '' : photo.Path, picture, props.scrolling);
    const state = [
        'thumbnail-card', styles.cell,
        props.stackOpen === false && styles.stacked, props.stackOpen && styles.unstacked,
        picked && 'selected', current && 'active', selected && 'multi', rejected && 'rejected',
    ].filter(Boolean).join(' ');

    return (
        <div
            role="gridcell"
            className={state}
            style={{ width }}
            tabIndex={props.tabStop ? 0 : -1}
            aria-label={cellName(props)}
            aria-colindex={props.column + 1}
            aria-selected={props.selecting ? selected : current}
            aria-current={current || undefined}
            data-index={props.index}
            onClick={e => props.onClick(photo, clickKind(e))}
            onDoubleClick={() => props.onOpen(photo)}
            // Arrows and Enter are the app's own keys; Space does what a click does.
            onKeyDown={e => {
                if (e.key !== ' ') return;
                e.preventDefault();
                props.onClick(photo, e.metaKey || e.ctrlKey ? 'add' : 'only');
            }}
        >
            <span className={styles.picture} style={{ height: picture }}>
                <Thumbnail src={large ?? mediaURL(photo.ThumbnailPath || photo.Path)} alt={baseName(photo.Path)} />
                <CellMarks
                    picked={picked}
                    rejected={rejected}
                    exported={props.exported}
                    score={props.score}
                    suggestion={props.suggestion}
                    rawFormat={props.pairedWith ? `RAW+${props.pairedWith}` : photo.isRAW ? photo.rawFormat : undefined}
                    duration={photo.IsVideo ? photo.Duration : undefined}
                />
                {props.stackCount && (
                    <button
                        type="button"
                        // Tab reaches the cell, where Enter opens the stack.
                        tabIndex={-1}
                        className={styles.count}
                        aria-label={props.stackOpen ? `Close the stack of ${props.stackCount}` : `Show the stack of ${props.stackCount}`}
                        aria-expanded={props.stackOpen}
                        // Drawn by the style: as text it would stand in the cell's name before
                        // the file name, which the name has to start with.
                        data-count={props.stackCount}
                        onClick={e => {
                            e.stopPropagation();
                            props.onToggleStack?.(photo.Path);
                        }}
                        onDoubleClick={e => e.stopPropagation()}
                    />
                )}
            </span>
            <span className={styles.line}>
                <span className={`star-rating ${styles.stars}`}>
                    {[1, 2, 3, 4, 5].map(star => (
                        <Star
                            key={star}
                            size={12}
                            aria-hidden="true"
                            className={`star ${star <= rating ? `filled ${styles.filled}` : styles.empty}`}
                            fill={star <= rating ? 'currentColor' : 'none'}
                            onClick={e => {
                                e.stopPropagation();
                                props.onRate(photo.Path, rating === star ? 0 : star);
                            }}
                        />
                    ))}
                </span>
                {props.starNote && (
                    <span className={styles.differ} title={props.starNote} aria-hidden="true">
                        <TriangleAlert size={12} />
                    </span>
                )}
                {width >= NAME_MIN && <span className={styles.name} aria-hidden="true">{baseName(photo.Path)}</span>}
            </span>
        </div>
    );
});
