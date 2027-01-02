import {act, cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../../wailsjs/go/app/App';
import {OwnAssistant} from './OwnAssistant';

vi.mock('../../../wailsjs/go/app/App');

const setup = (changes: object = {}) => ({
    providers: [{id: 'p1', name: 'OpenAI', model: 'gpt-6-luna', tested: true}],
    providerID: 'p1', model: 'gpt-6-luna', sendsTo: 'api.openai.com', tested: true, agreed: false,
    limitUSD: 0.5, priced: true, ...changes,
});
const answer = (value: object) => vi.mocked(backend.GetOwnAssistant).mockResolvedValue(value as never);

beforeEach(() => vi.resetAllMocks());
afterEach(cleanup);

describe('OwnAssistant', () => {
    it('shows nothing while it is not offered', async () => {
        vi.mocked(backend.GetOwnAssistant).mockRejectedValue(new Error('not offered'));
        const {container} = render(<OwnAssistant photoPath="" />);
        await waitFor(() => expect(backend.GetOwnAssistant).toHaveBeenCalled());
        expect(container.textContent).toBe('');
    });

    it('asks for the agreement before it is ready', async () => {
        answer(setup());
        vi.mocked(backend.GetOwnAssistantConsent).mockResolvedValue({
            version: 1, name: 'OpenAI', host: 'api.openai.com', sent: ['marks', 'conversation'], notSent: ['original'],
            notes: [], privacyPage: '', local: false,
        } as never);
        render(<OwnAssistant photoPath="" />);
        fireEvent.click(await screen.findByRole('button', {name: 'Set up'}));
        expect(await screen.findByText('what you write to it')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', {name: 'Agree to send photos to OpenAI'}));
        await waitFor(() => expect(backend.AgreeToOwnAssistant).toHaveBeenCalledWith(1, 'api.openai.com'));
    });

    it('has a model checked before anything else', async () => {
        answer(setup({tested: false}));
        vi.mocked(backend.TestOwnAssistant).mockResolvedValue({works: false, problem: 'CullSnap\'s assistant can\'t use this model'} as never);
        render(<OwnAssistant photoPath="" />);
        fireEvent.click(await screen.findByRole('button', {name: 'Check this model'}));
        expect((await screen.findByRole('alert')).textContent).toContain('can\'t use this model');
        expect(screen.queryByRole('button', {name: 'Set up'})).toBeNull();
    });
});

describe('the limit of a conversation', () => {
    it('is not saved when it is no amount', async () => {
        answer(setup());
        render(<OwnAssistant photoPath="" />);
        const field = await screen.findByLabelText(/Limit for one conversation/);
        fireEvent.change(field, {target: {value: 'lots'}});
        fireEvent.blur(field);
        expect((await screen.findByRole('alert')).textContent).toContain('$0.01 to $100');
        expect(backend.SetOwnAssistantLimit).not.toHaveBeenCalled();
    });
});

describe('the menu of models', () => {
    const model = (id: string, why = '', pictures = 'yes') => ({id, name: id, why, pictures});

    it('offers the suggested ones first and none that takes no picture', async () => {
        answer(setup());
        vi.mocked(backend.ListAIModels).mockResolvedValue(
            [model('gpt-old'), model('gpt-6.1-terra', 'stronger'), model('embed', '', 'no'), model('gpt-6-luna')] as never);
        vi.mocked(backend.TestOwnAssistant).mockResolvedValue({works: true} as never);
        render(<OwnAssistant photoPath="" />);
        // Nothing goes to the provider before the person asks for its list.
        const choose = await screen.findByRole('button', {name: 'Choose from a list'});
        expect(backend.ListAIModels).not.toHaveBeenCalled();
        fireEvent.click(choose);
        await userEvent.click(await screen.findByRole('combobox', {name: 'Model'}));
        expect((await screen.findAllByRole('option')).map(option => option.textContent))
            .toEqual(['gpt-6-luna', 'gpt-6.1-terra (stronger)', 'gpt-old']);
        await userEvent.click(screen.getByRole('option', {name: 'gpt-6.1-terra (stronger)'}));
        fireEvent.click(screen.getByRole('button', {name: 'Check this model'}));
        await waitFor(() => expect(backend.TestOwnAssistant).toHaveBeenCalledWith('p1', 'gpt-6.1-terra'));
    });

    it('drops the list of a provider that is not chosen any more', async () => {
        answer(setup({providers: [
            {id: 'p1', name: 'OpenAI', model: 'gpt-6-luna', tested: true},
            {id: 'p2', name: 'Other', model: 'other-model', tested: true},
        ]}));
        let arrive: (models: unknown) => void = () => {};
        vi.mocked(backend.ListAIModels).mockReturnValue(new Promise(done => { arrive = done; }) as never);
        render(<OwnAssistant photoPath="" />);
        fireEvent.click(await screen.findByRole('button', {name: 'Choose from a list'}));
        await userEvent.click(screen.getByRole('combobox', {name: 'Provider'}));
        await userEvent.click(await screen.findByRole('option', {name: 'Other'}));
        await act(async () => arrive([model('gpt-old')]));
        expect(screen.getByRole('textbox', {name: 'Model'})).toBeTruthy();
    });

    it('keeps the text field where a provider has no list', async () => {
        answer(setup());
        vi.mocked(backend.ListAIModels).mockResolvedValue([] as never);
        render(<OwnAssistant photoPath="" />);
        fireEvent.click(await screen.findByRole('button', {name: 'Choose from a list'}));
        expect((await screen.findByRole('alert')).textContent).toContain('no list of models');
        expect(screen.getByRole('textbox', {name: 'Model'})).toBeTruthy();
    });
});
