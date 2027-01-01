import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import * as runtime from '../../wailsjs/runtime/runtime';
import { REST_MS } from '../loupe/usePictures';
import { InfoTab, type InfoTabProps } from './InfoTab';
import { ASK_AGAIN_MS } from './usePhotoDetails';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');

beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(runtime.EventsOn).mockReturnValue(() => {});
    vi.mocked(App.GetHistogram).mockResolvedValue([]);
    vi.mocked(App.GetStaleVLMStatus).mockResolvedValue({ stale: false } as never);
});
afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.resetAllMocks();
});

const details = (path: string, more: object = {}) => ({
    path, name: path.slice(1), folder: '/p', size: 2_097_152, width: 6000, height: 4000,
    takenAt: '2026-05-01T14:03:09.25', dateFromFile: false,
    camera: 'X100', lens: '', iso: '400', aperture: '', shutter: '', ratingFile: '', ...more,
});

const opinion = {
    overall: 0.78, aesthetic: 0, composition: 0, sharpness: 0.9, face: 0, faces: 0,
    scene: '', description: '', issues: [] as string[],
};

const props = (more: Partial<InfoTabProps> = {}): InfoTabProps => ({
    path: '/a.jpg', open: true, revision: '', aiEnabled: true,
    onReanalyze: vi.fn(), onOpenAISettings: vi.fn(), ...more,
});

const rest = () => act(() => vi.advanceTimersByTimeAsync(REST_MS));

describe('InfoTab', () => {
    it('asks for the photo it rests on, and for none that are passed', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/c.jpg') as never);
        const { rerender } = render(<InfoTab {...props()} />);
        rerender(<InfoTab {...props({ path: '/b.jpg' })} />);
        rerender(<InfoTab {...props({ path: '/c.jpg' })} />);
        await rest();
        expect(App.GetPhotoDetails).toHaveBeenCalledExactlyOnceWith('/c.jpg');
        expect(screen.getByText('c.jpg')).toBeTruthy();
        expect(screen.getByText('6000 × 4000')).toBeTruthy();
        expect(screen.getByText('2.0 MB')).toBeTruthy();
        expect(screen.queryByText('Lens')).toBeNull();
    });

    it('drops an answer that arrives for a photo that is no longer current', async () => {
        let answerFirst: (value: never) => void = () => {};
        vi.mocked(App.GetPhotoDetails)
            .mockReturnValueOnce(new Promise(resolve => { answerFirst = resolve; }) as never)
            .mockResolvedValueOnce(details('/b.jpg') as never);
        const { rerender } = render(<InfoTab {...props()} />);
        await rest();
        rerender(<InfoTab {...props({ path: '/b.jpg' })} />);
        await rest();
        await act(async () => answerFirst(details('/a.jpg') as never));
        expect(screen.getByText('b.jpg')).toBeTruthy();
        expect(screen.queryByText('a.jpg')).toBeNull();
    });

    it('counts no photo that is only passed', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/c.jpg') as never);
        const { rerender } = render(<InfoTab {...props()} />);
        rerender(<InfoTab {...props({ path: '/b.jpg' })} />);
        rerender(<InfoTab {...props({ path: '/c.jpg' })} />);
        await rest();
        expect(App.GetHistogram).toHaveBeenCalledExactlyOnceWith('/c.jpg');
    });

    it('asks again until the stars are saved, and then no more', async () => {
        vi.mocked(App.GetPhotoDetails)
            .mockResolvedValueOnce(details('/a.jpg', { ratingFile: 'waiting' }) as never)
            .mockResolvedValueOnce(details('/a.jpg', { ratingFile: 'waiting' }) as never)
            .mockResolvedValue(details('/a.jpg', { ratingFile: 'saved' }) as never);
        render(<InfoTab {...props()} />);
        await rest();
        for (let i = 0; i < 4; i++) {
            await act(() => vi.advanceTimersByTimeAsync(ASK_AGAIN_MS));
            await rest();
        }
        expect(screen.getByText('Stars are saved beside the file.')).toBeTruthy();
        expect(App.GetPhotoDetails).toHaveBeenCalledTimes(3);
    });

    it('loads nothing while it is not on screen', async () => {
        render(<InfoTab {...props({ open: false })} />);
        await rest();
        expect(App.GetPhotoDetails).not.toHaveBeenCalled();
        expect(App.GetHistogram).not.toHaveBeenCalled();
    });

    it('asks again when what is known has changed', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg') as never);
        const { rerender } = render(<InfoTab {...props()} />);
        await rest();
        rerender(<InfoTab {...props({ revision: '0.5' })} />);
        await rest();
        expect(App.GetPhotoDetails).toHaveBeenCalledTimes(2);
    });

    it('names the model of a description where the backend does', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai: { ...opinion, describedBy: 'gpt-6-luna' } }) as never);
        render(<InfoTab {...props()} />);
        await rest();
        expect(screen.getByText('Description by gpt-6-luna')).toBeTruthy();
    });

    it('puts what a provider wrote and what this computer measured under their own names', async () => {
        const at = Date.UTC(2026, 9, 5, 12);
        const ai = {
            ...opinion, aesthetic: 0.8, description: 'Boats. Calm water.',
            described: { kind: 'provider', name: 'OpenAI', model: 'gpt-6-luna', at },
            measured: { kind: 'own', name: 'CullSnap', model: '', at: 0 },
        };
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai }) as never);
        const { container } = render(<InfoTab {...props()} />);
        await rest();
        const text = container.textContent;
        const order = ['OpenAI gpt-6-luna · ', 'Aesthetic', 'Calm water.', 'CullSnap’s models', 'Sharpness'].map(part => text.indexOf(part));
        expect(order).toEqual([...order].sort((a, b) => a - b));
        expect(order).not.toContain(-1);
        // The day of the measurement is not known, so none is shown.
        expect(screen.getByText('CullSnap’s models')).toBeTruthy();
    });

    it('has one heading where both were done on this computer', async () => {
        const ai = {
            ...opinion,
            described: { kind: 'own', name: 'CullSnap', model: 'gemma', at: Date.UTC(2026, 9, 5, 12) },
            measured: { kind: 'own', name: 'CullSnap', model: '', at: Date.UTC(2026, 9, 4, 12) },
        };
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai }) as never);
        render(<InfoTab {...props()} />);
        await rest();
        // The two were made on different days, so neither day is named for both.
        expect(screen.getByText('CullSnap’s models')).toBeTruthy();
    });

    it('dates the one heading where both were made on the same day', async () => {
        const at = Date.UTC(2026, 9, 5, 12);
        const ai = {
            ...opinion,
            described: { kind: 'own', name: 'CullSnap', model: 'gemma', at },
            measured: { kind: 'own', name: 'CullSnap', model: '', at: at + 60_000 },
        };
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai }) as never);
        render(<InfoTab {...props()} />);
        await rest();
        expect(screen.getByText(/^CullSnap’s models · /)).toBeTruthy();
    });

    it('shows only the parts that were measured', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai: opinion }) as never);
        render(<InfoTab {...props()} />);
        await rest();
        expect(screen.getByText('78')).toBeTruthy();
        expect(screen.getByText('Sharpness')).toBeTruthy();
        expect(screen.queryByText('Aesthetic')).toBeNull();
        expect(screen.queryByText('Composition')).toBeNull();
        expect(screen.queryByText('Face sharpness')).toBeNull();
    });

    it('shows the text of the model as text, never as markup', async () => {
        const description = '<img src=x onerror=alert(1)> here. <b>Bold</b> claim.';
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(
            details('/a.jpg', { ai: { ...opinion, description, issues: ['<script>x</script>'] } }) as never);
        const { container } = render(<InfoTab {...props()} />);
        await rest();
        expect(screen.getByText('<img src=x onerror=alert(1)> here.')).toBeTruthy();
        expect(screen.getByText('<b>Bold</b> claim.')).toBeTruthy();
        expect(screen.getByText('<script>x</script>')).toBeTruthy();
        expect(container.querySelector('img, b, script')).toBeNull();
    });

    it('offers to analyze again when the descriptions are out of date', async () => {
        vi.mocked(App.GetStaleVLMStatus).mockResolvedValue({ stale: true } as never);
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg', { ai: opinion }) as never);
        const onReanalyze = vi.fn();
        render(<InfoTab {...props({ onReanalyze })} />);
        await rest();
        screen.getByRole('button', { name: 'Re-analyze' }).click();
        expect(onReanalyze).toHaveBeenCalledOnce();
    });

    it.each([
        [{ aiEnabled: false }, 'AI analysis is off.'],
        [{}, 'Not analyzed'],
    ])('says why there is no opinion (%j)', async (more, said) => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.jpg') as never);
        render(<InfoTab {...props(more)} />);
        await rest();
        expect(screen.getByText(said)).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'AI settings' }) !== null).toBe(said === 'AI analysis is off.');
    });

    it('has nothing about camera or AI for a video', async () => {
        vi.mocked(App.GetPhotoDetails).mockResolvedValue(details('/a.mp4') as never);
        render(<InfoTab {...props({ path: '/a.mp4', isVideo: true })} />);
        await rest();
        expect(screen.getByRole('region', { name: 'File' })).toBeTruthy();
        expect(screen.queryByRole('region', { name: 'Camera' })).toBeNull();
        expect(screen.queryByRole('region', { name: 'AI opinion' })).toBeNull();
        expect(App.GetHistogram).not.toHaveBeenCalled();
    });

    it('says so when the details cannot be read', async () => {
        vi.mocked(App.GetPhotoDetails).mockRejectedValue(new Error('gone'));
        render(<InfoTab {...props()} />);
        await rest();
        expect(screen.getByText('The details of this photo could not be read.')).toBeTruthy();
    });
});
