import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { REST_MS } from '../loupe/usePictures';
import { FacesTab, type FacesTabProps } from './FacesTab';

vi.mock('../../wailsjs/go/app/App');

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.resetAllMocks();
});

const face = (n: number, clusterId = 0) => ({ picture: `/cache/faces/${n}.jpg`, clusterId, x: n / 10, y: 0.5 });

const props = (more: Partial<FacesTabProps> = {}): FacesTabProps => ({
    path: '/a.jpg', open: true, revision: '', analyzed: true, names: new Map([[7, 'Mia']]),
    onShowFace: vi.fn(), onShowPeople: vi.fn(), ...more,
});

const rest = () => act(() => vi.advanceTimersByTimeAsync(REST_MS));

describe('FacesTab', () => {
    it('names each face and goes to the one that is pressed', async () => {
        vi.mocked(App.GetFaceCrops).mockResolvedValue([face(1, 7), face(2)] as never);
        const onShowFace = vi.fn();
        render(<FacesTab {...props({ onShowFace })} />);
        await rest();
        expect(screen.getByRole('button', { name: 'Show Unnamed face at 100%' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: 'Show Mia at 100%' }));
        expect(onShowFace).toHaveBeenCalledExactlyOnceWith(face(1, 7));
    });

    it('draws one pixel of the photo on one pixel of the screen', async () => {
        vi.mocked(App.GetFaceCrops).mockResolvedValue([face(1)] as never);
        vi.stubGlobal('devicePixelRatio', 2);
        const { container } = render(<FacesTab {...props()} />);
        await rest();
        const picture = container.querySelector('img')!;
        Object.defineProperty(picture, 'naturalWidth', { value: 400 });
        fireEvent.load(picture);
        expect(picture.style.width).toBe('200px');
        vi.unstubAllGlobals();
    });

    it('cuts nothing while it is not on screen, nor for a video', async () => {
        const { rerender } = render(<FacesTab {...props({ open: false })} />);
        await rest();
        rerender(<FacesTab {...props({ path: '/a.mp4', isVideo: true })} />);
        await rest();
        expect(App.GetFaceCrops).not.toHaveBeenCalled();
    });

    it('asks only for the photo it rests on, and drops a late answer', async () => {
        let answerFirst: (value: never) => void = () => {};
        vi.mocked(App.GetFaceCrops)
            .mockReturnValueOnce(new Promise(resolve => { answerFirst = resolve; }) as never)
            .mockResolvedValueOnce([face(2)] as never);
        const { rerender } = render(<FacesTab {...props()} />);
        await rest();
        rerender(<FacesTab {...props({ path: '/passed.jpg' })} />);
        rerender(<FacesTab {...props({ path: '/b.jpg' })} />);
        await rest();
        await act(async () => answerFirst([face(1, 7)] as never));
        expect(App.GetFaceCrops).toHaveBeenCalledTimes(2);
        expect(screen.queryByRole('button', { name: 'Show Mia at 100%' })).toBeNull();
    });

    it('says that a RAW is shown from its preview', async () => {
        vi.mocked(App.GetFaceCrops).mockResolvedValue([face(1)] as never);
        render(<FacesTab {...props({ isRAW: true })} />);
        await rest();
        expect(screen.getByText('From the preview in the file')).toBeTruthy();
    });

    it.each([
        [{ analyzed: true }, 'No faces to show in this photo.'],
        [{ analyzed: false }, 'Not analyzed'],
    ])('says why there are no faces (%j)', async (more, said) => {
        vi.mocked(App.GetFaceCrops).mockResolvedValue([]);
        render(<FacesTab {...props(more)} />);
        await rest();
        expect(screen.getByText(said)).toBeTruthy();
    });
});
