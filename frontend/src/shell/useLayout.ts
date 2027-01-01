import { useCallback, useEffect, useRef, useState } from 'react';
import { GetLayout, SaveLayout } from '../../wailsjs/go/app/App';
import type { Order } from '../filters/filtering';
import { CELL, clampCell } from '../grid/gridLayout';
import type { Canvas } from '../loupe/canvas';
import { DEFAULT_LAYOUT, Layout, Pane, parseLayout, View } from './layout';

const SAVE_DELAY_MS = 500;

/** The layout of the window and how to change it. */
export interface LayoutState {
    layout: Layout;
    setView: (view: View) => void;
    setOrder: (order: Order) => void;
    /** Sets the width of the grid's cells, or changes it by a number of steps. */
    setCell: (size: number) => void;
    stepCell: (steps: number) => void;
    /** null puts the pane back to its default size. */
    resize: (pane: Pane, width: number | null) => void;
    toggleSidebar: () => void;
    toggleInspector: () => void;
    showInspector: () => void;
    /** Hides both side panels, or brings back the ones it hid. */
    togglePanels: () => void;
    setPairs: (pairs: boolean) => void;
    setAdvance: (advance: boolean) => void;
    setStrip: (strip: boolean) => void;
    setCanvas: (canvas: Canvas) => void;
}

/** Holds the layout and keeps it between starts. */
export function useLayout(): LayoutState {
    const [layout, setLayout] = useState<Layout>(DEFAULT_LAYOUT);
    // Set once the person has changed something: from then on what was saved
    // must not replace it, and before that there is nothing to save.
    const changed = useRef(false);
    const restoreRef = useRef<Layout['hidden'] | null>(null);

    useEffect(() => {
        GetLayout()
            .then(json => {
                if (json && !changed.current) setLayout(parseLayout(json));
            })
            .catch(e => console.error('[layout] failed to load:', e));
    }, []);

    useEffect(() => {
        if (!changed.current) return;
        const timer = setTimeout(() => {
            SaveLayout(JSON.stringify(layout)).catch(e => console.error('[layout] failed to save:', e));
        }, SAVE_DELAY_MS);
        return () => clearTimeout(timer);
    }, [layout]);

    const change = useCallback((next: (current: Layout) => Layout) => {
        changed.current = true;
        setLayout(next);
    }, []);
    const setHidden = (next: (hidden: Layout['hidden']) => Layout['hidden']) =>
        change(l => ({ ...l, hidden: next(l.hidden) }));

    return {
        layout,
        setView: view => change(l => ({ ...l, view })),
        setOrder: order => change(l => ({ ...l, order })),
        setPairs: pairs => change(l => ({ ...l, pairs })),
        setAdvance: advance => change(l => ({ ...l, advance })),
        setStrip: strip => change(l => ({ ...l, strip })),
        setCanvas: canvas => change(l => ({ ...l, canvas })),
        setCell: size => change(l => ({ ...l, cell: clampCell(size) })),
        stepCell: steps => change(l => ({ ...l, cell: clampCell(l.cell + steps * CELL.step) })),
        resize: (pane, width) => change(l => ({ ...l, [pane]: width ?? DEFAULT_LAYOUT[pane] })),
        toggleSidebar: () => setHidden(h => ({ ...h, sidebar: !h.sidebar })),
        toggleInspector: () => setHidden(h => ({ ...h, inspector: !h.inspector })),
        showInspector: () => setHidden(h => ({ ...h, inspector: false })),
        togglePanels: () => {
            const { hidden } = layout;
            if (!hidden.sidebar || !hidden.inspector) {
                restoreRef.current = hidden;
                setHidden(() => ({ sidebar: true, inspector: true }));
            } else {
                setHidden(() => restoreRef.current ?? DEFAULT_LAYOUT.hidden);
            }
        },
    };
}
