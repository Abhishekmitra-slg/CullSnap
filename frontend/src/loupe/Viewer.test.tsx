import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import { Viewer } from './Viewer';

vi.mock('../../wailsjs/go/app/App');

const photo = (path: string, extra: Record<string, unknown> = {}) =>
    model.Photo.createFrom({ Path: path, Size: 1, TakenAt: '', TrimStart: 0, TrimEnd: 0, ...extra });

const face = (bboxX: number, bboxY: number) =>
    ({ bboxX, bboxY, bboxW: 30, bboxH: 30, eyeSharpness: 0, expression: 0, confidence: 1 });

beforeEach(() => {
    // jsdom has no layout: it lacks ResizeObserver and every element is 0 by 0.
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        disconnect() {}
    });
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1000);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(500);
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

// load gives the shown photo a size, as a web view does once it has decoded it.
function load(name: string, width = 4000, height = 2000) {
    const img = screen.getByAltText(name) as HTMLImageElement;
    Object.defineProperty(img, 'naturalWidth', { value: width, configurable: true });
    Object.defineProperty(img, 'naturalHeight', { value: height, configurable: true });
    fireEvent.load(img);
}

// shown returns where the photo is drawn.
function shown(name: string) {
    const { left, top, width, height } = screen.getByAltText(name).parentElement!.style;
    return { left, top, width, height };
}

const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ...init });

const FIT = { left: '0px', top: '0px', width: '1000px', height: '500px' };
const MIDDLE = { left: '-1500px', top: '-750px', width: '4000px', height: '2000px' };

describe('zoom', () => {
    it('switches between fit and 100% with Z, and leaves with Escape', () => {
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        expect(shown('a.jpg')).toEqual(FIT);
        press('z');
        expect(shown('a.jpg')).toEqual(MIDDLE);
        press('Z');
        expect(shown('a.jpg')).toEqual(FIT);
        press('z');
        press('Escape');
        expect(shown('a.jpg')).toEqual(FIT);
    });

    it('works from the buttons', () => {
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        fireEvent.click(screen.getByRole('button', { name: '100%' }));
        expect(shown('a.jpg')).toEqual(MIDDLE);
        fireEvent.click(screen.getByRole('button', { name: 'Fit' }));
        expect(shown('a.jpg')).toEqual(FIT);
    });

    it('draws one photo pixel per screen pixel on a high-density screen', () => {
        vi.stubGlobal('devicePixelRatio', 2);
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');
        expect(shown('a.jpg')).toMatchObject({ width: '2000px', height: '1000px' });
    });

    it('does not shrink a photo that fit already shows in full', () => {
        // At one pixel per screen pixel this photo is 800 by 450 on a 2x screen,
        // which is smaller than the fit view's 889 by 500.
        vi.stubGlobal('devicePixelRatio', 2);
        const { rerender } = render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');

        rerender(<Viewer photo={photo('/p/small.jpg')} />);
        load('small.jpg', 1600, 900);
        const fitted = shown('small.jpg');
        expect(parseFloat(fitted.width)).toBeCloseTo(888.9, 0);
        expect((screen.getByRole('button', { name: '100%' }) as HTMLButtonElement).disabled).toBe(true);
        press('z');
        expect(shown('small.jpg')).toEqual(fitted);

        // The zoom is kept for the next photo that has more to show.
        rerender(<Viewer photo={photo('/p/b.jpg')} />);
        load('b.jpg');
        expect(shown('b.jpg')).toMatchObject({ width: '2000px' });
    });

    it('zooms into the clicked spot, and a second click goes back', () => {
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        const target = screen.getByAltText('a.jpg').parentElement!;
        vi.spyOn(target, 'getBoundingClientRect')
            .mockReturnValue({ left: 0, top: 0, width: 1000, height: 500 } as DOMRect);
        const click = () => {
            fireEvent.pointerDown(target, { button: 0, pointerId: 1, clientX: 250, clientY: 375 });
            fireEvent.pointerUp(target, { button: 0, pointerId: 1, clientX: 250, clientY: 375 });
        };
        click();
        expect(shown('a.jpg')).toMatchObject({ left: '-500px', top: '-1250px' });
        click();
        expect(shown('a.jpg')).toEqual(FIT);
    });

    it('pans by dragging and stays zoomed when the drag ends', () => {
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');
        const target = screen.getByAltText('a.jpg').parentElement!;
        fireEvent.pointerDown(target, { button: 0, pointerId: 1, clientX: 500, clientY: 250 });
        fireEvent.pointerMove(target, { pointerId: 1, clientX: 600, clientY: 300 });
        fireEvent.pointerUp(target, { button: 0, pointerId: 1, clientX: 600, clientY: 300 });
        expect(shown('a.jpg')).toMatchObject({ left: '-1400px', top: '-700px' });
    });

    it('pans with Shift+arrows and the wheel, and keeps those keys from the app', () => {
        const appKeys = vi.fn();
        window.addEventListener('keydown', appKeys);
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');

        press('ArrowRight', { shiftKey: true });
        expect(appKeys).toHaveBeenCalledTimes(1); // nothing to pan in the fit view

        press('z');
        press('ArrowRight', { shiftKey: true });
        press('ArrowDown', { shiftKey: true });
        expect(shown('a.jpg')).toMatchObject({ left: '-1650px', top: '-825px' });
        expect(appKeys).toHaveBeenCalledTimes(1);

        press('ArrowRight');
        expect(appKeys).toHaveBeenCalledTimes(2); // a plain arrow still moves between photos

        fireEvent.wheel(screen.getByAltText('a.jpg'), { deltaX: -100, deltaY: -50 });
        expect(shown('a.jpg')).toMatchObject({ left: '-1550px', top: '-775px' });
        window.removeEventListener('keydown', appKeys);
    });

    it('leaves the keys alone while a dialog is open', () => {
        const dialog = document.body.appendChild(document.createElement('div'));
        dialog.setAttribute('aria-modal', 'true');
        render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');
        expect(shown('a.jpg')).toEqual(FIT);
        dialog.remove();
    });

    it('keeps the zoom and the spot when moving to another photo, with one image in memory', () => {
        const { rerender, container } = render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');
        press('ArrowRight', { shiftKey: true });

        rerender(<Viewer photo={photo('/p/b.jpg')} />);
        expect(container.querySelectorAll('img')).toHaveLength(1);
        load('b.jpg', 8000, 4000);
        expect(shown('b.jpg')).toMatchObject({ width: '8000px', left: '-3800px' });
    });

    it('forgets the size of the last photo after a video', () => {
        const { rerender } = render(<Viewer photo={photo('/p/a.jpg')} />);
        load('a.jpg');
        press('z');
        rerender(<Viewer photo={photo('/p/c.mp4', { IsVideo: true, Duration: 1 })} />);
        expect(screen.queryByRole('button', { name: '100%' })).toBeNull();
        rerender(<Viewer photo={photo('/p/b.jpg')} />);
        expect(shown('b.jpg')).toEqual({ left: '', top: '', width: '', height: '' });
        load('b.jpg');
        expect(shown('b.jpg')).toEqual(MIDDLE);
    });

    it('steps through detected faces', () => {
        // In the 300px thumbnail of a 4000x2000 photo the faces are centered on
        // (75, 75) and (225, 75), which are the points (0.25, 0.5) and (0.75, 0.5).
        render(<Viewer photo={photo('/p/a.jpg')} faceDetections={[face(60, 60), face(210, 60)]} />);
        load('a.jpg');
        press('f');
        expect(shown('a.jpg')).toMatchObject({ left: '-500px', top: '-750px' });
        fireEvent.click(screen.getByRole('button', { name: 'Next face' }));
        expect(shown('a.jpg')).toMatchObject({ left: '-2500px', top: '-750px' });
        press('f');
        expect(shown('a.jpg')).toMatchObject({ left: '-500px' });
    });

    it('says that a RAW file is zoomed into its preview', () => {
        render(<Viewer photo={photo('/p/a.cr3', { isRAW: true, rawFormat: 'CR3' })} />);
        load('a.cr3', 1620, 1080);
        expect(screen.queryByRole('status')).toBeNull();
        press('z');
        expect(screen.getByRole('status').textContent).toBe('RAW preview, 1620 × 1080');
    });
});

describe('a face to go to', () => {
    it('is shown at 100% when the photo is ready, and then reported', () => {
        const goTo = { path: '/p/a.jpg', x: 0.5, y: 0.3 };
        const onWent = vi.fn();
        const { rerender } = render(<Viewer photo={photo('/p/a.jpg')} goTo={goTo} onWent={onWent} />);
        expect(onWent).not.toHaveBeenCalled();
        load('a.jpg', 6000, 4000);
        expect(document.querySelector('.viewer-photo')!.classList).toContain('zoomed');
        expect(onWent).toHaveBeenCalledOnce();

        press('z'); // back to fit, and the request is gone
        rerender(<Viewer photo={photo('/p/a.jpg')} goTo={null} onWent={onWent} />);
        expect(document.querySelector('.viewer-photo')!.classList).not.toContain('zoomed');
        expect(onWent).toHaveBeenCalledOnce();
    });
});

describe('face boxes', () => {
    it('are buttons with names, so that the keyboard reaches them', () => {
        const onFaceClick = vi.fn();
        render(<Viewer photo={photo('/p/a.jpg')} aiPanelVisible onFaceClick={onFaceClick}
            faceDetections={[{ ...face(10, 10), eyeSharpness: 0.9, clusterId: 3 }, face(100, 100)]} />);
        load('a.jpg');
        const toggle = screen.getByRole('button', { name: 'Face boxes' });
        expect(toggle.getAttribute('aria-pressed')).toBe('false');
        fireEvent.click(toggle);
        expect(screen.getByRole('button', { name: 'Face' })).toBeTruthy();
        const person = screen.getByRole('button', { name: 'Show this person, 90% sharpness' });
        fireEvent.focus(person);
        expect(screen.getByText('90% sharpness')).toBeTruthy();
        fireEvent.click(person);
        expect(onFaceClick).toHaveBeenCalledWith(3);
    });
});
