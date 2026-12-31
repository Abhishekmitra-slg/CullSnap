import { act, renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { emptySelection, selectionReducer, selectionTargets, type Selection, type SelectionAction, useSelection } from './useSelection';

const order = ['a', 'b', 'c', 'd'];

function run(...actions: SelectionAction[]): Selection {
    return actions.reduce(selectionReducer, emptySelection);
}

describe('selectionReducer', () => {
    it.each<[string, SelectionAction[], string, string[]]>([
        ['click', [{ type: 'select', path: 'b' }], 'b', ['b']],
        ['shift+click', [{ type: 'select', path: 'b' }, { type: 'extend', path: 'd', order }], 'd', ['b', 'c', 'd']],
        ['shift back over the anchor', [{ type: 'select', path: 'c' }, { type: 'extend', path: 'd', order }, { type: 'extend', path: 'a', order }], 'a', ['a', 'b', 'c']],
        ['shift with nothing current', [{ type: 'extend', path: 'c', order }], 'c', ['c']],
        ['ctrl+click adds', [{ type: 'select', path: 'a' }, { type: 'toggle', path: 'c' }], 'c', ['a', 'c']],
        ['ctrl+click removes', [{ type: 'select', path: 'a' }, { type: 'toggle', path: 'c' }, { type: 'toggle', path: 'c' }], 'c', ['a']],
        ['select all keeps the current photo', [{ type: 'select', path: 'b' }, { type: 'all', order }], 'b', order],
        ['escape', [{ type: 'select', path: 'b' }, { type: 'all', order }, { type: 'collapse' }], 'b', ['b']],
        ['a filter hides some', [{ type: 'select', path: 'b' }, { type: 'all', order }, { type: 'retain', order: ['b', 'd'] }], 'b', ['b', 'd']],
        ['a filter hides the current photo', [{ type: 'select', path: 'a' }, { type: 'toggle', path: 'b' }, { type: 'toggle', path: 'c' }, { type: 'retain', order: ['b'] }], 'c', ['b']],
        ['a filter hides all but the current photo', [{ type: 'select', path: 'a' }, { type: 'toggle', path: 'b' }, { type: 'toggle', path: 'b' }, { type: 'toggle', path: 'a' }, { type: 'retain', order: ['a'] }], 'a', ['a']],
    ])('%s', (_name, actions, current, selected) => {
        const state = run(...actions);
        expect(state.current).toBe(current);
        expect([...state.selected].sort()).toEqual(selected);
    });
});

describe('selectionTargets', () => {
    it.each<[string, SelectionAction[], string[]]>([
        ['nothing', [], []],
        ['one photo', [{ type: 'select', path: 'a' }], ['a']],
        ['two or more', [{ type: 'select', path: 'a' }, { type: 'extend', path: 'b', order }], ['a', 'b']],
        ['the current photo, if only another one is left selected', [{ type: 'select', path: 'a' }, { type: 'toggle', path: 'c' }, { type: 'toggle', path: 'c' }], ['c']],
    ])('%s', (_name, actions, targets) => {
        expect(selectionTargets(run(...actions))).toEqual(targets);
    });
});

describe('useSelection', () => {
    const view = (current: string) => renderHook(shown => useSelection(current, shown), { initialProps: order });

    it('never marks a current photo that a filter took out of the selection', () => {
        const { result, rerender } = view('a');
        act(() => result.current.selectAll(order));
        rerender(['b', 'c']);
        expect(result.current.targets).toEqual(['b', 'c']);

        rerender(['c']);
        expect(result.current.targets).toEqual(['c']);
        rerender(['d']);
        expect(result.current.targets).toEqual(['a']);
    });

    it('keeps a lone current photo markable when a filter hides it', () => {
        const { result, rerender } = view('a');
        rerender(['b']);

        expect(result.current.targets).toEqual(['a']);
    });
});
