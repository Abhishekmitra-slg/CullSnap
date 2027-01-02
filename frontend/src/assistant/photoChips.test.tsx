import {cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, expect, it, vi} from 'vitest';
import {Markdown} from './Markdown';
import {PhotoChips, photoIDs} from './photoChips';

vi.mock('../../wailsjs/runtime/runtime', () => ({BrowserOpenURL: vi.fn()}));
afterEach(cleanup);

it.each([
    ['p1 is sharper than p12.', ['p1', 'p12']],
    ['(p3), p4: both', ['p3', 'p4']],
    ['IMG_p1.jpg, p1.jpg, mp4, p0, a/p2', []],
])('finds the ids in %s', (text, want) => expect(photoIDs(text)).toEqual(want));

it('shows only known ids as chips', () => {
    const onPick = vi.fn();
    render(
        <PhotoChips.Provider value={id => id === 'p1' ? {name: 'beach.jpg', thumbnail: 'x', onPick} : undefined}>
            <Markdown text="Keep p1, not p2." />
        </PhotoChips.Provider>,
    );
    fireEvent.click(screen.getByRole('button', {name: 'beach.jpg'}));
    expect(onPick).toHaveBeenCalled();
    expect(screen.getByText(/p2/)).toBeTruthy();
});
