import {act, cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import type {RunLine} from '../backend';
import {PastRuns} from './PastRuns';

vi.mock('../../wailsjs/go/app/App');

const run = (id: number, over: Partial<RunLine> = {}): RunLine => ({
    id, kind: 'describe', folder: '/Shoots/Harbour', at: 0, outcome: 'done', photos: 24,
    source: 'provider', name: 'OpenAI', model: 'gpt', costUSD: 0.12, costKnown: true, tokens: 900, countedLater: false, ...over,
});

afterEach(cleanup);
// Braces: Vitest calls whatever a hook returns.
beforeEach(() => {
    vi.mocked(App.GetAIRuns).mockReset();
});

const open = async (props: Partial<Parameters<typeof PastRuns>[0]> = {}) => {
    const user = userEvent.setup();
    render(<PastRuns revision={0} folder="/Shoots/Harbour" analyzing={false} onShowPhotos={() => true} {...props} />);
    expect(App.GetAIRuns).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', {name: 'Earlier AI work'}));
    return user;
};

describe('earlier AI work', () => {
    it('says who worked, on how many photos, what it used and how it ended', async () => {
        vi.mocked(App.GetAIRuns).mockResolvedValue([
            run(3),
            run(2, {kind: 'score', source: 'own', costUSD: 0, tokens: 0, photos: 1, outcome: 'stopped'}),
            run(1, {costKnown: false, tokens: 1_900_000, outcome: ''}),
        ] as never);
        await open();

        const items = await screen.findAllByRole('listitem');
        expect(items[0].textContent).toContain('OpenAI gpt · 24 photos · $0.12 · ');
        expect(items[1].textContent).toContain('CullSnap’s models · 1 photo · ');
        expect(items[1].textContent).toContain('Stopped');
        expect(items[2].textContent).toContain('1.9 million tokens');
        expect(items[2].textContent).toContain('Did not finish');
    });

    it('leaves out a run that has not ended while an analysis runs', async () => {
        vi.mocked(App.GetAIRuns).mockResolvedValue([run(1, {outcome: ''})] as never);
        await open({analyzing: true});
        expect(await screen.findByText('Nothing recorded')).toBeTruthy();
    });

    it('shows the photos of a run, and says so when none are in the open folder', async () => {
        vi.mocked(App.GetAIRuns).mockResolvedValue([run(7)] as never);
        vi.mocked(App.GetRunPhotos).mockResolvedValue(['/Shoots/Harbour/a.jpg']);
        const onShowPhotos = vi.fn(() => false);
        const user = await open({onShowPhotos});

        await user.click(await screen.findByRole('button', {name: 'Show these photos'}));

        expect(App.GetRunPhotos).toHaveBeenCalledWith(7);
        expect(onShowPhotos).toHaveBeenCalledWith(['/Shoots/Harbour/a.jpg']);
        expect(screen.getByText('None of them are in the open folder.')).toBeTruthy();
    });

    it('drops the photos of a run that arrive after another folder is open', async () => {
        vi.mocked(App.GetAIRuns).mockResolvedValue([run(7)] as never);
        let answer: (paths: string[]) => void = () => undefined;
        vi.mocked(App.GetRunPhotos).mockReturnValue(new Promise<string[]>(resolve => { answer = resolve; }) as never);
        const onShowPhotos = vi.fn(() => true);
        const user = userEvent.setup();
        const view = render(<PastRuns revision={0} folder="/a" analyzing={false} onShowPhotos={onShowPhotos} />);
        await user.click(screen.getByRole('button', {name: 'Earlier AI work'}));
        await user.click(await screen.findByRole('button', {name: 'Show these photos'}));

        view.rerender(<PastRuns revision={0} folder="/b" analyzing={false} onShowPhotos={onShowPhotos} />);
        await act(async () => answer(['/a/x.jpg']));

        expect(onShowPhotos).not.toHaveBeenCalled();
    });

    it('asks for the next page', async () => {
        const first = Array.from({length: 50}, (_, i) => run(100 - i));
        vi.mocked(App.GetAIRuns).mockResolvedValueOnce(first as never).mockResolvedValueOnce([run(1)] as never);
        const user = await open();
        await user.click(await screen.findByRole('button', {name: 'Show earlier'}));

        expect(App.GetAIRuns).toHaveBeenLastCalledWith(51);
        expect(await screen.findAllByRole('listitem')).toHaveLength(51);
        expect(screen.queryByRole('button', {name: 'Show earlier'})).toBeNull();
    });
});
