import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { model } from '../../wailsjs/go/models';
import { Compare, type CompareProps } from './Compare';

vi.mock('../../wailsjs/go/app/App');

const photo = (n: string) => model.Photo.createFrom({ Path: `/p/${n}.jpg`, ThumbnailPath: `/t/${n}.jpg`, Size: 1, TakenAt: 'x' });
const names = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];
const big = new Map(names.map(n => [`/p/${n}.jpg`, { width: 6000, height: 4000 }]));

function show(props: Partial<CompareProps> = {}) {
    const noop = () => {};
    render(<Compare candidates={names.slice(0, 2).map(photo)} start="/p/a.jpg" canvas="dark" sizes={big}
        marks={{ picked: new Set(), rejected: new Set(), ratings: {} }}
        onPick={noop} onReject={noop} onUnflag={noop} onRate={noop} onClearRating={noop} onWin={noop}
        onUndo={noop} onRedo={noop} onFocus={noop} onClose={noop} {...props} />);
}

const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ...init });
const later = (ms = 500) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
const originals = () => [...document.querySelectorAll('img')].map(i => i.getAttribute('src')!)
    .filter(src => /%2Fp%2F|\/p\//.test(src) && !src.includes('size=screen'));
const drawn = (name: string) => screen.getByAltText<HTMLImageElement>(`${name}.jpg`);

beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        disconnect() {}
    });
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(400);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(600);
});

afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
});

describe('originals', () => {
    it('are loaded for the focused photo alone while sizes are unknown', async () => {
        show({ candidates: names.slice(0, 6).map(photo), sizes: new Map() });
        expect(originals()).toHaveLength(0);
        await later();
        expect(originals()).toHaveLength(1);
        press('ArrowRight');
        await later();
        expect(originals()).toHaveLength(1);
        expect(originals()[0]).toContain('b.jpg');
    });

    it('are not asked for while photos run through a place at 100%', async () => {
        show({ candidates: names.map(photo) });
        press('z');
        await later();
        const before = originals().length;
        press('ArrowDown');
        await later(50);
        press('ArrowDown');
        await later(50);
        expect(originals()).toHaveLength(before - 1);
        await later();
        expect(originals()).toHaveLength(before);
    });

    it('stand in for a screen picture that fails', async () => {
        show();
        fireEvent.error(drawn('a'));
        await later();
        expect(originals()).toHaveLength(1);
    });
});

describe('panning', () => {
    it('adds up several moves that arrive before the next draw', async () => {
        show();
        press('z');
        const view = drawn('a').parentElement!;
        const start = parseFloat(drawn('a').style.left);
        const event = (type: string, x: number) => {
            const e = new MouseEvent(type, { bubbles: true, button: 0, clientX: x, clientY: 100 });
            Object.defineProperty(e, 'pointerId', { value: 1 });
            view.dispatchEvent(e);
        };
        act(() => { event('pointerdown', 300); });
        act(() => {
            event('pointermove', 280);
            event('pointermove', 260);
            event('pointermove', 240);
        });
        expect(parseFloat(drawn('a').style.left)).toBeCloseTo(start - 60, 0);
    });
});

describe('faces', () => {
    const face = (x: number, side: number, clusterId?: number) => ({ bboxX: x, bboxY: 50, bboxW: side, bboxH: side, clusterId });
    const answer = (path: string) => ({
        detections: path.includes('/a.') ? [face(40, 20)] : [face(40, 10), face(200, 60)],
    });
    const left = (name: string) => parseFloat(drawn(name).style.left);

    it('without a person go to the largest face of each photo', async () => {
        vi.mocked(backend.GetPhotoAIScore).mockImplementation(path => Promise.resolve(answer(path)) as never);
        show();
        press('f');
        await later(0);
        // The face of b at 230 of 300 lies right of that of a at 50.
        expect(left('b')).toBeLessThan(left('a'));
    });

    it('that arrive after the focus moved are dropped', async () => {
        let arrive = () => {};
        const wait = new Promise<void>(resolve => { arrive = resolve; });
        vi.mocked(backend.GetPhotoAIScore).mockImplementation(path => wait.then(() => answer(path)) as never);
        show();
        press('f');
        press('ArrowRight');
        await act(async () => { arrive(); await wait; });
        await later(0);
        expect(document.querySelector('[data-zoomed]')).toBeNull();
    });
});

describe('Enter', () => {
    it('is not a win while something outside has the focus', () => {
        const onWin = vi.fn();
        show({ onWin });
        const divider = document.body.appendChild(document.createElement('div'));
        divider.setAttribute('role', 'separator');
        fireEvent.keyDown(divider, { key: 'Enter' });
        divider.remove();
        expect(onWin).not.toHaveBeenCalled();
        press('Enter');
        expect(onWin).toHaveBeenCalled();
    });
});
