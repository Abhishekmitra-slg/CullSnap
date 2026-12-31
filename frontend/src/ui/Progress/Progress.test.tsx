import {act, cleanup, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {Progress} from './Progress';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe('Progress', () => {
    it('says how far the work is', () => {
        render(<Progress label="Exporting" value={3} max={12} />);
        const bar = screen.getByRole('progressbar', {name: 'Exporting'});

        expect(bar.getAttribute('aria-valuenow')).toBe('3');
        expect(bar.getAttribute('aria-valuemax')).toBe('12');
    });

    it('gives no number while the length is unknown, and stands still in a hidden window', () => {
        render(<Progress label="Looking" />);
        const bar = screen.getByRole('progressbar', {name: 'Looking'});
        const indicator = () => bar.lastElementChild!.previousElementSibling ?? bar;
        expect(bar.getAttribute('aria-valuenow')).toBeNull();
        const moving = indicator().innerHTML;

        vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
        act(() => { document.dispatchEvent(new Event('visibilitychange')); });

        expect(indicator().innerHTML).not.toBe(moving);
    });
});
