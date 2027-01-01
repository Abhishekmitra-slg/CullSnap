import {act, cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import type {HistoryLine} from '../backend';
import {AIHistory} from './AIHistory';
import {actionText, sourceText} from './history';

vi.mock('../../wailsjs/go/app/App', () => ({GetPhotoHistory: vi.fn(), LogFrontendError: vi.fn(() => Promise.resolve())}));

const line = (id: number, over: Partial<HistoryLine> = {}): HistoryLine =>
    ({id, at: 0, action: 'scored', value: '', kind: 'own', name: 'CullSnap', model: 'm', ...over});

afterEach(cleanup);
// Braces: Vitest calls whatever a hook returns, and mockReset returns the mock.
beforeEach(() => {
    vi.mocked(App.GetPhotoHistory).mockReset();
});

describe('AI on this photo', () => {
    it('reads nothing until it is opened, then shows three lines and the earlier ones', async () => {
        vi.mocked(App.GetPhotoHistory).mockResolvedValue([5, 4, 3, 2, 1].map(id => line(id)) as never);
        const user = userEvent.setup();
        render(<AIHistory path="/p/a.jpg" revision="1" />);
        expect(App.GetPhotoHistory).not.toHaveBeenCalled();

        await user.click(screen.getByRole('button', {name: 'AI on this photo'}));
        expect(await screen.findAllByRole('listitem')).toHaveLength(3);

        await user.click(screen.getByRole('button', {name: 'Show earlier'}));
        expect(screen.getAllByRole('listitem')).toHaveLength(5);
        expect(screen.queryByRole('button', {name: 'Show earlier'})).toBeNull();
    });

    it('asks for the next page once all it has is shown', async () => {
        const first = Array.from({length: 50}, (_, i) => line(100 - i));
        vi.mocked(App.GetPhotoHistory).mockResolvedValueOnce(first as never).mockResolvedValueOnce([line(1)] as never);
        const user = userEvent.setup();
        render(<AIHistory path="/p/a.jpg" revision="1" />);
        await user.click(screen.getByRole('button', {name: 'AI on this photo'}));
        await user.click(await screen.findByRole('button', {name: 'Show earlier'}));
        await user.click(screen.getByRole('button', {name: 'Show earlier'}));

        expect(App.GetPhotoHistory).toHaveBeenLastCalledWith('/p/a.jpg', 51);
        expect(await screen.findAllByRole('listitem')).toHaveLength(51);
    });

    it('drops older lines that arrive after a newer list, and forgets a failure', async () => {
        const first = Array.from({length: 50}, (_, i) => line(100 - i));
        let answer: (lines: HistoryLine[]) => void = () => undefined;
        vi.mocked(App.GetPhotoHistory)
            .mockResolvedValueOnce(first as never)
            .mockRejectedValueOnce(new Error('busy'))
            .mockReturnValueOnce(new Promise<HistoryLine[]>(resolve => { answer = resolve; }) as never)
            .mockResolvedValueOnce([line(200)] as never);
        const user = userEvent.setup();
        const view = render(<AIHistory path="/p/a.jpg" revision="1" />);
        await user.click(screen.getByRole('button', {name: 'AI on this photo'}));
        await user.click(await screen.findByRole('button', {name: 'Show earlier'}));

        await user.click(screen.getByRole('button', {name: 'Show earlier'}));
        expect(await screen.findByText('The record of this photo could not be read.')).toBeTruthy();
        await user.click(screen.getByRole('button', {name: 'Show earlier'}));

        view.rerender(<AIHistory path="/p/a.jpg" revision="2" />);
        await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(1));
        await act(async () => answer([line(1)]));
        expect(screen.getAllByRole('listitem')).toHaveLength(1);
        expect(screen.queryByText('The record of this photo could not be read.')).toBeNull();
    });

    it('says so where nothing is recorded, and where it cannot be read', async () => {
        const user = userEvent.setup();
        vi.mocked(App.GetPhotoHistory).mockResolvedValue([] as never);
        render(<AIHistory path="/p/a.jpg" revision="1" />);
        await user.click(screen.getByRole('button', {name: 'AI on this photo'}));
        expect(await screen.findByText('Nothing recorded')).toBeTruthy();
        cleanup();

        vi.mocked(App.GetPhotoHistory).mockRejectedValue(new Error('no'));
        render(<AIHistory path="/p/a.jpg" revision="1" />);
        await user.click(screen.getByRole('button', {name: 'AI on this photo'}));
        expect(await screen.findByText('The record of this photo could not be read.')).toBeTruthy();
    });
});

describe('the sentences of the record', () => {
    it.each([
        [{action: 'faces', value: 'faces=2 closed=1'}, '2 faces found'],
        [{action: 'faces', value: 'faces=0 closed=0'}, 'No faces found'],
        [{action: 'described', value: 'copied=1'}, 'Description copied from the other file'],
        [{action: 'ranked', value: 'rank=2 of=14'}, 'Ranked 2 of 14'],
        [{action: 'cleared', value: 'what=description why=file_changed'}, 'Description deleted because the file changed'],
        [{action: 'cleared', value: 'what=scores why=asked'}, 'Scores deleted'],
        [{action: 'something new', value: ''}, 'Changed'],
    ])('says %o as %s', (over, text) => expect(actionText(line(1, over))).toBe(text));

    it.each([
        [{}, 'CullSnap’s models'],
        [{action: 'described', model: 'gemma'}, 'CullSnap’s model (gemma)'],
        [{action: 'cleared', model: ''}, 'CullSnap'],
        [{kind: 'provider', name: 'OpenAI', model: 'gpt'}, 'OpenAI gpt'],
        [{kind: 'person', name: '', model: ''}, 'you'],
        [{kind: 'connection', name: 'Nightly script', model: ''}, 'Nightly script'],
    ])('names %o as %s', (over, text) => expect(sourceText(line(1, over))).toBe(text));
});
