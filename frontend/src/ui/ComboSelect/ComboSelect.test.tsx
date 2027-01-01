import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {useState} from 'react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {isShortcutBlocked} from '../../shortcuts';
import {Dialog} from '../Dialog/Dialog';
import {ComboSelect, type ComboSelectGroup} from './ComboSelect';

afterEach(cleanup);

const groups: ComboSelectGroup[] = [
    {label: 'Recommended', options: [{value: 'luna', label: 'Luna', note: 'lowest cost', detail: '$0.29'}]},
    {label: 'All models', options: [{value: 'sol', label: 'Sol'}, {value: 'terra', label: 'Terra'}]},
    {label: "Can't see pictures", collapsed: true, disabled: true, options: [{value: 'embed', label: 'Embed'}]},
];

async function open(props: Partial<Parameters<typeof ComboSelect>[0]> = {}) {
    const onChange = vi.fn();
    const user = userEvent.setup();
    render(<ComboSelect label="Model" groups={groups} value="luna" onChange={onChange} {...props} />);
    const box = screen.getByRole('combobox', {name: 'Model'});
    await user.click(box);
    const field = await screen.findByRole('combobox', {name: 'Filter'});
    await waitFor(() => expect(document.activeElement).toBe(field));
    return {user, box, field, onChange};
}

const names = () => screen.getAllByRole('option').map(o => o.textContent);
const highlighted = (field: HTMLElement) =>
    document.getElementById(field.getAttribute('aria-activedescendant') ?? '')?.textContent;

describe('ComboSelect', () => {
    it('shows the label of its value, or the placeholder, or a value that no group has', () => {
        const {rerender} = render(<ComboSelect label="Model" groups={groups} value="luna" onChange={() => {}} />);
        const box = screen.getByRole('combobox', {name: 'Model'});
        expect(box.textContent).toBe('Luna');
        rerender(<ComboSelect label="Model" groups={groups} value={null} onChange={() => {}} />);
        expect(box.textContent).toBe('Choose…');
        rerender(<ComboSelect label="Model" groups={groups} value="typed-name" onChange={() => {}} />);
        expect(box.textContent).toBe('typed-name');
    });

    it('opens a list of named groups with the chosen line selected', async () => {
        const {field} = await open();
        expect(screen.getByRole('dialog', {name: 'Model'}).getAttribute('aria-modal')).toBe('true');
        expect(field.getAttribute('aria-expanded')).toBe('true');
        expect(field.getAttribute('aria-controls')).toBe(screen.getByRole('listbox').id);
        expect(screen.getByRole('group', {name: 'Recommended'})).toBeTruthy();
        expect(screen.getByRole('group', {name: 'All models'})).toBeTruthy();
        expect(screen.getByRole('option', {name: /^Luna.*lowest cost.*\$0.29$/}).getAttribute('aria-selected')).toBe('true');
        expect(names()).toEqual(['Luna · lowest cost $0.29', 'Sol', 'Terra', "Can't see pictures (1), show"]);
    });

    it('filters as the person types, and Enter takes the first match', async () => {
        const {user, box, onChange} = await open();
        await user.keyboard('terr');
        expect(names()).toEqual(['Terra']);

        await user.keyboard('{Enter}');

        expect(onChange).toHaveBeenCalledExactlyOnceWith('terra');
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        await waitFor(() => expect(document.activeElement).toBe(box));
    });

    it('is used with the keyboard alone, and starts unfiltered the next time', async () => {
        const {user, box, field, onChange} = await open();
        await user.keyboard('{ArrowDown}');
        expect(highlighted(field)).toBe('Sol');
        await user.keyboard('x{Escape}');
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        await waitFor(() => expect(document.activeElement).toBe(box));
        expect(onChange).not.toHaveBeenCalled();

        await user.keyboard('{ArrowDown}');
        const again = await screen.findByRole('combobox', {name: 'Filter'});
        expect((again as HTMLInputElement).value).toBe('');
        expect(names()).toHaveLength(4);
    });

    it('opens a closed group on request, whose lines cannot be chosen', async () => {
        const {user, field, onChange} = await open();
        expect(screen.queryByRole('option', {name: 'Embed'})).toBeNull();

        await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}');
        expect(highlighted(field)).toBe("Can't see pictures (1), show");
        await user.keyboard('{Enter}');

        const embed = await screen.findByRole('option', {name: 'Embed'});
        expect(embed.getAttribute('aria-disabled')).toBe('true');
        expect(screen.getByRole('group', {name: "Can't see pictures"})).toBeTruthy();
        await user.keyboard('{ArrowDown}{Enter}');
        await user.click(embed);
        expect(screen.getByRole('listbox')).toBeTruthy();
        expect(onChange).not.toHaveBeenCalled();

        await user.click(screen.getByRole('option', {name: "Can't see pictures (1), hide"}));
        expect(screen.queryByRole('option', {name: 'Embed'})).toBeNull();
    });

    it('says so when nothing matches, and keeps the action', async () => {
        const onSelect = vi.fn();
        const {user, onChange} = await open({action: {label: 'Type a name…', onSelect}});
        await user.keyboard('my-model');
        expect(screen.getByRole('status').textContent).toContain('No matches');
        expect(names()).toEqual(['Type a name…']);

        await user.keyboard('{Enter}');

        expect(onSelect).toHaveBeenCalledExactlyOnceWith('my-model');
        expect(onChange).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
    });

    it('leaves the focus where the action puts it', async () => {
        const user = userEvent.setup();
        function Screen() {
            const [typing, setTyping] = useState(false);
            return (
                <>
                    <ComboSelect label="Model" groups={groups} value={null} onChange={() => {}}
                        action={{label: 'Type a name…', onSelect: () => setTyping(true)}} />
                    {typing && <input aria-label="Name" ref={field => field?.focus()} />}
                </>
            );
        }
        render(<Screen />);
        await user.click(screen.getByRole('combobox', {name: 'Model'}));
        await user.click(await screen.findByRole('option', {name: 'Type a name…'}));

        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        await new Promise(done => setTimeout(done, 50));
        expect(document.activeElement).toBe(screen.getByRole('textbox', {name: 'Name'}));
    });

    it('keeps its keys from the photo shortcuts', async () => {
        const {field} = await open();
        const event = new KeyboardEvent('keydown', {key: 's'});
        Object.defineProperty(event, 'target', {value: field});
        expect(isShortcutBlocked(event)).toBe(true);
    });

    it('closes alone on Escape inside a dialog', async () => {
        const user = userEvent.setup();
        const onClose = vi.fn();
        render(
            <Dialog onClose={onClose} title="Provider">
                <ComboSelect label="Model" groups={groups} value={null} onChange={() => {}} />
            </Dialog>,
        );
        await user.click(await screen.findByRole('combobox', {name: 'Model'}));
        await screen.findByRole('listbox');
        // Before the list has the focus, Escape belongs to the dialog.
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('combobox', {name: 'Filter'})));

        await user.keyboard('{Escape}');

        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(onClose).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog', {name: 'Provider'})).toBeTruthy();
    });
});
