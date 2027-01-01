import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { Dialog } from '../ui/Dialog/Dialog';
import { Guide, type GuideProps } from './Guide';
import { pageInFront } from './inFront';
import { PAGES } from './pages';
import { searchGuide } from './search';

vi.mock('../../wailsjs/go/app/App');

beforeEach(() => {
    vi.mocked(backend.GetChangelog).mockResolvedValue('## [v2.0.0] - 2026-01-02\n\n### Features\n\n- A new thing\n');
});
afterEach(cleanup);

function open(props: Partial<GuideProps> = {}) {
    const given = { page: 'start', os: 'darwin', onSetting: vi.fn(), onCommands: vi.fn(), onShortcuts: vi.fn(), onClose: vi.fn(), ...props };
    return { user: userEvent.setup(), given, ...render(<Guide {...given} />) };
}
const title = () => screen.getByRole('heading', { level: 2, name: name => name !== 'CullSnap guide' });

describe('Guide', () => {
    it('opens every page, and marks it in the list', async () => {
        const { user } = open();
        const list = screen.getByRole('navigation', { name: 'Pages of the guide' });
        for (const page of PAGES) {
            await user.click(within(list).getByRole('button', { name: page.title }));
            expect(title().textContent).toBe(page.title);
            expect(list.querySelector('[aria-current="page"]')?.textContent).toBe(page.title);
        }
    });

    it('moves the focus to the heading of the page', async () => {
        const { user } = open();
        await user.click(within(screen.getByRole('navigation')).getByRole('button', { name: 'Undo' }));
        await waitFor(() => expect(document.activeElement).toBe(title()));
    });

    it('opens at the page that was read last', async () => {
        const { user, unmount } = open();
        await user.click(within(screen.getByRole('navigation')).getByRole('button', { name: 'Undo' }));
        unmount();
        open({ page: undefined });
        expect(title().textContent).toBe('Undo');
    });

    it('shows the keys and settings of a page, and opens a setting', async () => {
        const { user, given } = open({ page: 'marks' });
        expect(screen.getByText('Pick, or take the pick away')).toBeTruthy();
        await user.click(screen.getAllByRole('button', { name: 'Advance after marking' })[0]);
        expect(given.onSetting).toHaveBeenCalledWith('general', 'Advance after marking');
    });

    it('names a setting without a link where that would lose a dialog', () => {
        open({ page: 'marks', onSetting: undefined });
        expect(screen.queryByRole('button', { name: 'Advance after marking' })).toBeNull();
        expect(screen.getAllByText('Advance after marking')).not.toHaveLength(0);
    });

    it.each([['windows', true], ['darwin', false]])('says on %s whether descriptions are missing', (os, said) => {
        open({ page: 'describe', os });
        expect(!!screen.queryByText(/does not run on Windows/)).toBe(said);
    });

    it('finds a page and opens it', async () => {
        const { user } = open();
        await user.type(screen.getByRole('searchbox'), 'lightroom');
        await user.click(within(screen.getByRole('list', { name: 'Pages found' })).getAllByRole('button')[0]);
        expect(title().textContent).toBe('Stars in other programs');
    });

    it('offers the command box for what it does not know', async () => {
        const { user, given } = open();
        await user.type(screen.getByRole('searchbox'), 'zzzz');
        await user.click(screen.getByRole('button', { name: 'Search in the command box' }));
        expect(given.onCommands).toHaveBeenCalledOnce();
    });

    it('shows the best page while typing, and Enter goes to it', async () => {
        const { user } = open();
        await user.type(screen.getByRole('searchbox'), 'lightroom');
        expect(title().textContent).toBe('Stars in other programs');
        expect(document.activeElement).toBe(screen.getByRole('searchbox'));
        await user.keyboard('{Escape}');
        expect(title().textContent).toBe('Your first shoot');
        await user.type(screen.getByRole('searchbox'), 'lightroom{Enter}');
        await waitFor(() => expect(document.activeElement).toBe(title()));
        expect(title().textContent).toBe('Stars in other programs');
        expect(screen.getByRole<HTMLInputElement>('searchbox').value).toBe('');
    });

    it('opens the list of all keys', async () => {
        const { user, given } = open({ page: 'commands' });
        await user.click(screen.getByRole('button', { name: 'Show all keys' }));
        expect(given.onShortcuts).toHaveBeenCalledOnce();
    });

    it('closes alone with Escape when it is over a dialog', async () => {
        const below = vi.fn();
        const user = userEvent.setup();
        const onClose = vi.fn();
        render(<Dialog title="Export" guide="export" onClose={below}>text</Dialog>);
        expect(pageInFront()).toBe('export');
        render(<Guide page="export" os="" onClose={onClose} />);
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledOnce();
        expect(below).not.toHaveBeenCalled();
    });

    it('ends with the changes of each version', async () => {
        open({ page: 'changes' });
        expect(await screen.findByText(/A new thing/)).toBeTruthy();
    });
});

describe('searchGuide', () => {
    it.each([
        ['duplicates', 'similar'], ['zoom', 'view'], ['delete rejects', 'rejects'], ['api key', 'providers'],
        ['canvas', 'window'], ['keep ai engine', 'describe'], ['iphone', 'devices'], ['trim', 'video'],
    ])('finds %s', (query, id) => {
        expect(searchGuide(query).map(hit => hit.page.id)).toContain(id);
    });

    it('shows the line that has the words, and each page once', () => {
        const hits = searchGuide('darktable');
        expect(hits).toHaveLength(1);
        expect(hits[0].line).toContain('darktable');
    });
});
