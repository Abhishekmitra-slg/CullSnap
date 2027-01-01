import { CANVAS_CHOICES, type Canvas } from '../loupe/canvas';
// The sizes of the window's panes. Pure functions, so that they can be tested
// without a window.

import type { Order } from '../filters/filtering';
import { CELL, clampCell } from '../grid/gridLayout';

export type Pane = 'sidebar' | 'grid' | 'inspector';

/** Which of the two ways of looking at a shoot is on screen. */
export type View = 'grid' | 'cull';

/** What is remembered between starts. */
export interface Layout {
    sidebar: number;
    /** null until the person has sized it: a share of the window. */
    grid: number | null;
    inspector: number;
    hidden: { sidebar: boolean; inspector: boolean };
    view: View;
    /** The width of a cell of the grid. */
    cell: number;
    /** The order of the photos. */
    order: Order;
    /** Whether a RAW and its JPEG or HEIC are shown as one photo. */
    pairs: boolean;
    /** Whether a mark moves on to the next photo. */
    advance: boolean;
    /** In view Cull: the photos in a strip below the large one, not in a grid beside it. */
    strip: boolean;
    canvas: Canvas;
}

export const DEFAULT_LAYOUT: Layout = {
    sidebar: 220,
    grid: null,
    inspector: 300,
    hidden: { sidebar: false, inspector: true },
    view: 'cull',
    cell: CELL.default,
    order: 'time',
    pairs: true,
    advance: false,
    strip: false,
    canvas: 'theme',
};

export const SIDEBAR = { min: 180, max: 320 };
export const INSPECTOR = { min: 260, max: 420 };
export const GRID_MIN = 280;
export const PHOTO_MIN = 300;
/** The width of the track a divider has to itself. */
export const DIVIDER = 5;

const ORDERS: Order[] = ['time', 'name', 'stars', 'score'];
const GRID_DEFAULT_SHARE = 0.3;
const GRID_MAX_SHARE = 0.6;

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(value, max));

/** The widths on screen. A hidden pane is 0 wide, and so is the grid in view Grid, which fills the middle. */
export interface PaneWidths {
    sidebar: number;
    grid: number;
    inspector: number;
}

/**
 * Fits the remembered sizes into the window. When it is too narrow the grid gives
 * up width first, then the inspector, then the sidebar.
 */
export function fitPanes(windowWidth: number, layout: Layout): PaneWidths {
    const cull = layout.view === 'cull';
    const widths = {
        sidebar: layout.hidden.sidebar ? 0 : layout.sidebar,
        grid: cull && !layout.strip ? defaultOr(layout.grid, windowWidth) : 0,
        inspector: layout.hidden.inspector ? 0 : layout.inspector,
    };
    const smallest = { sidebar: SIDEBAR.min, grid: GRID_MIN, inspector: INSPECTOR.min };
    let over = widths.sidebar + widths.grid + widths.inspector + middleMin(layout.view) + dividers(layout) - windowWidth;
    for (const pane of ['grid', 'inspector', 'sidebar'] as const) {
        if (over <= 0) break;
        const given = Math.min(over, Math.max(0, widths[pane] - smallest[pane]));
        widths[pane] -= given;
        over -= given;
    }
    return widths;
}

/** The range a divider can be dragged in without pushing another pane below its smallest width. */
export function paneRange(pane: Pane, windowWidth: number, layout: Layout): { min: number; max: number } {
    const widths = fitPanes(windowWidth, layout);
    const [min, max] = pane === 'sidebar' ? [SIDEBAR.min, SIDEBAR.max]
        : pane === 'inspector' ? [INSPECTOR.min, INSPECTOR.max]
            : [GRID_MIN, Math.floor(windowWidth * GRID_MAX_SHARE)];
    const others = widths.sidebar + widths.grid + widths.inspector - widths[pane];
    const room = windowWidth - others - middleMin(layout.view) - dividers(layout);
    return { min, max: Math.max(min, Math.min(max, room)) };
}

/** Reads what was saved. Anything damaged or out of range becomes the default. */
export function parseLayout(json: string): Layout {
    let saved: unknown;
    try {
        saved = JSON.parse(json);
    } catch {
        return DEFAULT_LAYOUT;
    }
    if (!isObject(saved)) return DEFAULT_LAYOUT;
    const hidden = isObject(saved.hidden) ? saved.hidden : {};
    const within = (value: unknown, min: number, max: number) =>
        typeof value === 'number' && value >= min && value <= max ? value : undefined;
    return {
        sidebar: within(saved.sidebar, SIDEBAR.min, SIDEBAR.max) ?? DEFAULT_LAYOUT.sidebar,
        // The largest grid depends on the window, which fitPanes looks after.
        grid: within(saved.grid, GRID_MIN, 10_000) ?? DEFAULT_LAYOUT.grid,
        inspector: within(saved.inspector, INSPECTOR.min, INSPECTOR.max) ?? DEFAULT_LAYOUT.inspector,
        hidden: {
            sidebar: typeof hidden.sidebar === 'boolean' ? hidden.sidebar : DEFAULT_LAYOUT.hidden.sidebar,
            inspector: typeof hidden.inspector === 'boolean' ? hidden.inspector : DEFAULT_LAYOUT.hidden.inspector,
        },
        view: saved.view === 'grid' || saved.view === 'cull' ? saved.view : DEFAULT_LAYOUT.view,
        cell: typeof saved.cell === 'number' ? clampCell(saved.cell) : DEFAULT_LAYOUT.cell,
        order: ORDERS.find(order => order === saved.order) ?? DEFAULT_LAYOUT.order,
        pairs: typeof saved.pairs === 'boolean' ? saved.pairs : DEFAULT_LAYOUT.pairs,
        advance: typeof saved.advance === 'boolean' ? saved.advance : DEFAULT_LAYOUT.advance,
        strip: typeof saved.strip === 'boolean' ? saved.strip : DEFAULT_LAYOUT.strip,
        canvas: CANVAS_CHOICES.find(c => c.value === saved.canvas)?.value ?? DEFAULT_LAYOUT.canvas,
    };
}

function isObject(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null;
}

function defaultOr(grid: number | null, windowWidth: number): number {
    const wanted = grid ?? Math.round(windowWidth * GRID_DEFAULT_SHARE);
    return clamp(wanted, GRID_MIN, Math.max(GRID_MIN, Math.floor(windowWidth * GRID_MAX_SHARE)));
}

// What the pane in the middle needs: the photo in view Cull, the grid in view Grid.
function middleMin(view: View): number {
    return view === 'cull' ? PHOTO_MIN : GRID_MIN;
}

function dividers(layout: Layout): number {
    const count = (layout.hidden.sidebar ? 0 : 1) + (layout.hidden.inspector ? 0 : 1) + (layout.view === 'cull' && !layout.strip ? 1 : 0);
    return count * DIVIDER;
}
