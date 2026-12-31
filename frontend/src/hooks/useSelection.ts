import { useCallback, useReducer } from 'react';

/**
 * Which photo the large view shows, and which photos the next key applies to.
 * Photos are named by path, and order is always the list as it is displayed.
 */
export interface Selection {
    /** The photo the large view shows, '' for none. */
    current: string;
    /** Where a Shift selection starts. */
    anchor: string;
    selected: ReadonlySet<string>;
}

export type SelectionAction =
    | { type: 'select'; path: string }
    | { type: 'extend'; path: string; order: string[] }
    | { type: 'toggle'; path: string }
    | { type: 'all'; order: string[] }
    | { type: 'collapse' }
    | { type: 'retain'; order: string[] };

export const emptySelection: Selection = { current: '', anchor: '', selected: new Set() };

function only(path: string): Selection {
    return { current: path, anchor: path, selected: new Set(path ? [path] : []) };
}

/** A pure reducer, so that every rule of selecting is one row of a test table. */
export function selectionReducer(state: Selection, action: SelectionAction): Selection {
    switch (action.type) {
    case 'select':
        return only(action.path);
    case 'extend': {
        const anchor = action.order.includes(state.anchor) ? state.anchor : state.current;
        const from = action.order.indexOf(anchor);
        const to = action.order.indexOf(action.path);
        if (from < 0 || to < 0) return only(action.path);
        const range = action.order.slice(Math.min(from, to), Math.max(from, to) + 1);
        return { current: action.path, anchor, selected: new Set(range) };
    }
    case 'toggle': {
        const selected = new Set(state.selected);
        if (!selected.delete(action.path)) selected.add(action.path);
        return { current: action.path, anchor: action.path, selected };
    }
    case 'all':
        return { ...state, selected: new Set(action.order) };
    case 'collapse':
        return { ...state, anchor: state.current, selected: new Set(state.current ? [state.current] : []) };
    case 'retain': {
        // A photo that is no longer shown must not be marked by the next key.
        const shown = new Set(action.order);
        const selected = new Set([...state.selected].filter(path => shown.has(path)));
        // With nothing else left, the current photo stays even when it is hidden:
        // the large view still shows it, and a second key must still reach it.
        if (selected.size === 0 && state.current) selected.add(state.current);
        return { ...state, anchor: shown.has(state.anchor) ? state.anchor : state.current, selected };
    }
    }
}

/**
 * The photos a mark applies to: the selection if it has two or more, otherwise
 * the current photo.
 */
export function selectionTargets(state: Selection): string[] {
    if (state.selected.size >= 2) return [...state.selected];
    return state.current ? [state.current] : [];
}

/**
 * Holds the selection of the grid. The current photo belongs to the caller: when
 * it changes without one of these actions, only the new one is selected. Photos
 * that are no longer shown drop out, so that no key can mark what can't be seen.
 */
export function useSelection(current: string, shown: string[]) {
    const [state, dispatch] = useReducer(selectionReducer, emptySelection);
    // Adjusted while rendering, not in an effect, so that there is no frame in
    // which a key applies to the old selection.
    if (state.current !== current) {
        dispatch({ type: 'select', path: current });
    } else if (state.selected.size > 1 || (state.selected.size === 1 && !state.selected.has(current))) {
        const visible = new Set(shown);
        if ([...state.selected].some(path => !visible.has(path))) {
            dispatch({ type: 'retain', order: shown });
        }
    }
    // A current photo that a filter took out of a selection leaves it to the rest.
    const dropped = state.selected.size > 0 && !state.selected.has(state.current) && !shown.includes(state.current);
    return {
        selected: state.selected,
        targets: dropped ? [...state.selected] : selectionTargets(state),
        select: useCallback((path: string) => dispatch({ type: 'select', path }), []),
        extend: useCallback((path: string, order: string[]) => dispatch({ type: 'extend', path, order }), []),
        toggle: useCallback((path: string) => dispatch({ type: 'toggle', path }), []),
        selectAll: useCallback((order: string[]) => dispatch({ type: 'all', order }), []),
        collapse: useCallback(() => dispatch({ type: 'collapse' }), []),
    };
}
