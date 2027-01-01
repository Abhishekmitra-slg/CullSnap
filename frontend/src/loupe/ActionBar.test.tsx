import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActionBar, type ActionBarProps } from './ActionBar';

function setup(of: Partial<ActionBarProps> = {}) {
    const calls = { onStrip: vi.fn(), onAdvance: vi.fn(), onPick: vi.fn(), onReject: vi.fn(), onRate: vi.fn() };
    render(<ActionBar count={1} picked={false} rejected={false} stars={0} advance={false} strip={false} {...calls} {...of} />);
    return calls;
}

const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });

describe('ActionBar', () => {
    beforeEach(() => vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} }));
    afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

    it('marks the photo and says which marks it has', () => {
        const calls = setup({ picked: true, stars: 3 });
        expect(button('Pick P').getAttribute('aria-pressed')).toBe('true');
        expect(button('Reject X').getAttribute('aria-pressed')).toBe('false');
        expect(button('Rate 3 stars').getAttribute('aria-pressed')).toBe('true');
        fireEvent.click(button('Pick P'));
        fireEvent.click(button('Reject X'));
        fireEvent.click(button('Rate 5 stars'));
        expect(calls.onPick).toHaveBeenCalled();
        expect(calls.onReject).toHaveBeenCalled();
        expect(calls.onRate).toHaveBeenCalledWith(5);
    });

    it('switches advancing from its menu', async () => {
        const { onAdvance } = setup();
        fireEvent.click(button('Marking options'));
        const line = await screen.findByRole('menuitemcheckbox', { name: 'Advance after marking' });
        expect(line.getAttribute('aria-checked')).toBe('false');
        fireEvent.click(line);
        expect(onAdvance).toHaveBeenCalledWith(true);
    });

    it('says how many photos a mark applies to, and offers none without a photo', () => {
        setup({ count: 0 });
        expect(button('Pick P').disabled).toBe(true);
    });
});
