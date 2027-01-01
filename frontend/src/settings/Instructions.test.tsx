import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {InstructionCheck, PromptPreview} from '../backend';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { Instructions } from './Instructions';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');

const checked = (over: Partial<InstructionCheck> = {}) => InstructionCheck.createFrom({
    kept: '', dropped: [], localCharacters: 0, tokensPerPhoto: 150, usdPerThousandPhotos: 0.02, priced: true, ...over,
});

const show = () => render(
    <Instructions report={async (_, change) => { await change(); return true; }}
        labels={{ 'aria-labelledby': 'title', 'aria-describedby': undefined }} />,
);

describe('Instructions', () => {
    beforeEach(() => {
        vi.mocked(backend.GetVLMCustomInstructions).mockResolvedValue('Prefer natural light.');
        vi.mocked(backend.CheckInstructions).mockResolvedValue(checked());
        vi.mocked(backend.SetVLMCustomInstructions).mockImplementation(async text => text);
        vi.mocked(backend.GetPromptPreview).mockImplementation(async step => PromptPreview.createFrom({
            system: 'Judge the photo.', yours: 'Prefer natural light.', message: `the ${step} message`,
        }));
        vi.mocked(ClipboardSetText).mockResolvedValue(true);
    });
    afterEach(() => {
        cleanup();
        vi.resetAllMocks();
    });

    it('counts the characters and says what they add', async () => {
        show();
        expect(await screen.findByText(
            '21 / 2,000 · adds about 150 tokens per photo, about $0.02 per 1,000 photos', {}, { timeout: 2000 },
        )).toBeDefined();
    });

    it('leaves the price out when none is known, and says how much this computer reads', async () => {
        vi.mocked(backend.CheckInstructions).mockResolvedValue(checked({ priced: false, localCharacters: 500 }));
        show();
        expect(await screen.findByText('21 / 2,000 · adds about 150 tokens per photo', {}, { timeout: 2000 })).toBeDefined();
        expect(screen.getByText('The model on this computer reads only the first 500 characters.')).toBeDefined();
    });

    it('names a line that was left out', async () => {
        vi.mocked(backend.CheckInstructions).mockResolvedValue(checked({ dropped: ['{"aesthetic": 1}'] }));
        vi.mocked(backend.SetVLMCustomInstructions).mockResolvedValue('Prefer natural light.');
        show();
        const box = screen.getByRole('textbox');
        await screen.findByDisplayValue('Prefer natural light.');
        await userEvent.type(box, '{enter}{{"aesthetic": 1}');
        await userEvent.tab();
        expect(await screen.findByText(
            'CullSnap left out one line because it looks like CullSnap’s own answer format: “{"aesthetic": 1}”')).toBeDefined();
        expect((box as HTMLTextAreaElement).value).toBe('Prefer natural light.');
    });

    it('shows the whole prompt of each step, and copies the one shown', async () => {
        show();
        await userEvent.click(screen.getByRole('button', { name: 'Show the full prompt' }));
        expect(await screen.findByText('the describe message')).toBeDefined();
        expect(screen.getAllByText('Judge the photo.').length).toBeGreaterThan(0);
        await userEvent.click(screen.getByRole('tab', { name: 'Compare' }));
        await userEvent.click(screen.getByRole('button', { name: 'Copy' }));
        expect(ClipboardSetText).toHaveBeenCalledWith(expect.stringContaining('the compare message'));
        expect(screen.getByRole('button', { name: 'Copied' })).toBeDefined();
    });
});
