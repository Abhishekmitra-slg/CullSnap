// How cells are arranged. Pure functions, so that they can be tested without a window.

export const CELL = { min: 96, max: 320, step: 8, default: 128 };
/** The space between cells, and between rows. */
export const GAP = 6;
/** The space between a cell's edge and its picture. */
export const PADDING = 6;
/** The line with the stars and the file name. */
const LINE = 22;
/** Below this width there is only room for the stars. */
export const NAME_MIN = 128;

export interface GridArrangement {
    columns: number;
    rows: number;
    /** At least the chosen size: cells share the width that is left over. */
    cell: number;
    /** The side of the square the picture fits into. */
    picture: number;
    rowHeight: number;
}

export function arrange(width: number, size: number, count: number): GridArrangement {
    const columns = Math.max(1, Math.floor((width + GAP) / (size + GAP)));
    // One column narrower than the chosen size takes the width there is.
    const cell = Math.floor((width - GAP * (columns - 1)) / columns);
    const picture = Math.max(0, cell - 2 * PADDING);
    return { columns, rows: Math.ceil(count / columns), cell, picture, rowHeight: picture + 2 * PADDING + LINE + GAP };
}

/** The nearest size the slider has. */
export function clampCell(size: number): number {
    const stepped = CELL.min + Math.round((size - CELL.min) / CELL.step) * CELL.step;
    return Math.max(CELL.min, Math.min(CELL.max, stepped));
}
