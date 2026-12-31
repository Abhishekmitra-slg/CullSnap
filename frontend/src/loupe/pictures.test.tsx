import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GetPhotoEXIF } from '../../wailsjs/go/app/App';
import { model } from '../../wailsjs/go/models';
import { nearby, REST_MS } from './usePictures';
import { Viewer } from './Viewer';

vi.mock('../../wailsjs/go/app/App');

const photos = Array.from({ length: 2000 }, (_, i) => model.Photo.createFrom(
    { Path: `/p/${i}.jpg`, ThumbnailPath: `/t/${i}.jpg`, Size: 1, TakenAt: '', TrimStart: 0, TrimEnd: 0 }));
const sizes = new Map(photos.map(p => [p.Path, { width: 6000, height: 4000 }]));

// A server that answers only when the test says so.
class SlowImage {
    private fail: () => void = () => {};
    static all: SlowImage[] = [];
    static held = () => SlowImage.all.filter(i => i.src !== '');
    src = '';
    private done: () => void = () => {};
    constructor() { SlowImage.all.push(this); }
    decode() {
        return new Promise<void>((resolve, reject) => {
            this.done = resolve;
            this.fail = () => reject(new Error('no picture'));
        });
    }
    async answer() { await act(async () => this.done()); }
    async refuse() { await act(async () => this.fail()); }
}

beforeEach(() => {
    vi.useFakeTimers();
    SlowImage.all = [];
    vi.stubGlobal('Image', SlowImage);
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        disconnect() {}
    });
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1000);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(500);
    vi.mocked(GetPhotoEXIF).mockResolvedValue(undefined as never);
});

afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

const view = (at: number) => <Viewer photo={photos[at]} photos={photos} sizes={sizes} />;
const drawn = (at: number) => decodeURIComponent(screen.getByAltText(`${at}.jpg`).getAttribute('src')!);
const rest = () => act(() => { vi.advanceTimersByTime(REST_MS); });
const asked = () => SlowImage.held().map(i => /\/p\/(\d+)/.exec(decodeURIComponent(i.src))![1]);

describe('the large view', () => {
    it('shows the thumbnail until the screen picture is decoded, and never nothing', async () => {
        const { rerender } = render(view(10));
        expect(drawn(10)).toContain('/t/10.jpg');
        rest();
        expect(drawn(10)).toContain('/t/10.jpg');
        await SlowImage.held()[0].answer();
        expect(drawn(10)).toContain('/p/10.jpg');
        expect(drawn(10)).toContain('size=screen');

        // The next one was asked for ahead of time, so it is sharp at once.
        await SlowImage.held()[1].answer();
        rerender(view(11));
        expect(drawn(11)).toContain('size=screen');
    });

    it('never leaves the last photo on screen under the next one', () => {
        const { rerender } = render(view(0));
        const first = screen.getByAltText('0.jpg');
        rerender(view(1));
        expect(screen.getByAltText('1.jpg')).not.toBe(first);
        expect(first.isConnected).toBe(false);
    });

    it('draws the photo at its own proportions before any picture has loaded', () => {
        render(view(0));
        const { width, height } = screen.getByAltText('0.jpg').parentElement!.style;
        expect([width, height]).toEqual(['750px', '500px']);
    });

    it('asks for no pictures while the arrow key is held', () => {
        const { rerender } = render(view(0));
        for (let at = 1; at < 20; at++) {
            act(() => { vi.advanceTimersByTime(30); });
            rerender(view(at));
        }
        expect(SlowImage.all).toHaveLength(0);
        rest();
        expect(asked()).toEqual(['19', '20', '21', '22', '18']);
    });

    it('holds at most five pictures over many photos', () => {
        const { rerender, container } = render(view(0));
        for (let at = 0; at < photos.length; at++) {
            rerender(view(at));
            rest();
        }
        expect(SlowImage.held().length).toBeLessThanOrEqual(5);
        expect(container.querySelectorAll('img')).toHaveLength(1);
    });

    it('asks for the original only for 100%, and drops it when the photo changes', async () => {
        const { rerender } = render(view(0));
        rest();
        const originals = () => SlowImage.held().filter(i => !i.src.includes('size=screen'));
        expect(originals()).toHaveLength(0);
        act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z' })); });
        expect(originals()).toHaveLength(1);
        expect(screen.getByRole('status').textContent).toBe('Not at full size yet');
        await originals()[0].answer();
        expect(screen.queryByRole('status')).toBeNull();
        expect(drawn(0)).not.toContain('size=screen');
        const { width } = screen.getByAltText('0.jpg').parentElement!.style;
        expect(width).toBe('6000px');

        act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z' })); });
        expect(originals()).toHaveLength(0);
        rerender(view(1));
        expect(originals()).toHaveLength(0);
    });
});

describe('a held arrow key', () => {
    const originals = () => SlowImage.all.filter(i => !i.src.includes('size=screen') && i.src !== '');
    const hold = (show: (at: number) => void) => {
        for (let at = 1; at < 20; at++) {
            act(() => { vi.advanceTimersByTime(30); });
            show(at);
        }
    };

    it('asks for no originals at 100%', () => {
        const { rerender } = render(view(0));
        rest();
        act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z' })); });
        SlowImage.all = [];
        hold(at => rerender(view(at)));
        expect(SlowImage.all).toHaveLength(0);
        rest();
        expect(originals().map(i => i.src)).toEqual([expect.stringContaining('%2Fp%2F19.jpg')]);
    });

    it('draws thumbnails of photos whose size is not read yet', () => {
        const unsized = (at: number) => <Viewer photo={photos[at]} photos={photos} />;
        const { rerender } = render(unsized(0));
        hold(at => {
            rerender(unsized(at));
            expect(drawn(at)).toContain(`/t/${at}.jpg`);
        });
        // What a thumbnail measures is not the size of the photo.
        const img = screen.getByAltText('19.jpg') as HTMLImageElement;
        Object.defineProperty(img, 'naturalWidth', { value: 300 });
        Object.defineProperty(img, 'naturalHeight', { value: 200 });
        fireEvent.load(img);
        expect(img.parentElement!.style.width).toBe('');
        rest();
        expect(drawn(19)).toContain('/p/19.jpg');
    });
});

describe('a screen picture that fails', () => {
    it('leaves the thumbnail until the original is there, and also when that fails', async () => {
        render(view(0));
        rest();
        await SlowImage.held()[0].refuse();
        expect(drawn(0)).toContain('/t/0.jpg');
        const original = SlowImage.held().find(i => /%2Fp%2F0\.jpg&v=1-$/.test(i.src))!;
        await original.refuse();
        expect(drawn(0)).toContain('/t/0.jpg');
    });

    it('gives way to the original', async () => {
        render(view(0));
        rest();
        await SlowImage.held()[0].refuse();
        await SlowImage.held().find(i => /%2Fp%2F0\.jpg&v=1-$/.test(i.src))!.answer();
        expect(drawn(0)).toContain('/p/0.jpg');
    });
});

describe('nearby', () => {
    const names = (at: number, direction: number) =>
        nearby(photos.slice(0, 6), photos[at], direction).map(p => p.Path.slice(3, -4));

    it.each<[string, number, number, string[]]>([
        ['both ways when the person has not moved', 2, 0, ['2', '3', '1', '4', '0']],
        ['further ahead going forward', 2, 1, ['2', '3', '4', '5', '1']],
        ['further ahead going back', 3, -1, ['3', '2', '1', '0', '4']],
        ['only what there is at the end', 5, 1, ['5', '4']],
    ])('looks %s', (_, at, direction, expected) => {
        expect(names(at, direction)).toEqual(expected);
    });
});
