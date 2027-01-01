import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useEditMenu } from './useEditMenu';

const listeners = new Map<string, () => void>();
vi.mock('./useBackendEvent', () => ({
    useBackendEvent: (name: string, listener: () => void) => listeners.set(name, listener),
}));

const actions = { undo: vi.fn(), redo: vi.fn() };
const typing = vi.fn();

beforeEach(() => {
    document.execCommand = typing;
    renderHook(() => useEditMenu(actions));
});
afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    document.body.innerHTML = '';
});

describe('useEditMenu', () => {
    it('undoes and redoes what was done to the photos', () => {
        listeners.get('menu:undo')!();
        expect(actions.undo).toHaveBeenCalledOnce();
        listeners.get('menu:redo')!();
        expect(actions.redo).toHaveBeenCalledOnce();
        expect(typing).not.toHaveBeenCalled();
    });

    it('undoes typing in a text box, also in a dialog', () => {
        document.body.innerHTML = '<div aria-modal="true"><input type="text"></div>';
        document.querySelector('input')!.focus();
        listeners.get('menu:undo')!();
        expect(typing).toHaveBeenCalledWith('undo');
        expect(actions.undo).not.toHaveBeenCalled();
    });

    it.each(['<div aria-modal="true"></div>', '<div data-takes-keys></div>'])('waits while %s is open', html => {
        document.body.innerHTML = html;
        listeners.get('menu:undo')!();
        expect(actions.undo).not.toHaveBeenCalled();
        expect(typing).not.toHaveBeenCalled();
    });
});
