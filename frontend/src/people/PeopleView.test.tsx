import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { isShortcutBlocked } from '../shortcuts';
import { PeopleView } from './PeopleView';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);
beforeEach(() => {
    vi.mocked(App.RenameFaceCluster).mockResolvedValue();
    vi.mocked(App.MergeFaceClusters).mockResolvedValue();
    vi.mocked(App.HideFaceCluster).mockResolvedValue();
    vi.mocked(App.GetPersonPicture).mockResolvedValue('');
    vi.mocked(App.GetVLMRankingsForFolder).mockResolvedValue([]);
    vi.mocked(App.GetLatestFaceMerge).mockResolvedValue({ into: 0, name: '' });
});

const person = (id: number, label: string) => ({ id, label, count: 2, thumbnail: `/${id}.jpg` });

async function openPeople(clusters = [person(1, 'Mia'), person(2, 'Person 2')]) {
    const onPeopleChanged = vi.fn();
    const onShow = vi.fn();
    const onClose = vi.fn();
    const onShowPhoto = vi.fn();
    const props = {
        people: clusters, hiddenPeople: [person(3, 'Stranger')], currentDir: '/photos', isAnalyzing: false, scores: {}, filtered: [],
        onShow, onShowPhoto, pictureOf: (path: string) => path, onPeopleChanged, onClose,
    };
    const { container, rerender: again } = render(<PeopleView {...props} />);
    const rerender = (next: Parameters<typeof PeopleView>[0]) => again(<PeopleView {...next} />);
    const user = userEvent.setup();
    return { user, container, rerender, props, onPeopleChanged, onShow, onShowPhoto, onClose };
}

const menuButton = (label: string) => screen.getByRole('button', { name: `Rename, merge or hide ${label}` });

const menuTakesFocus = () => waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('menuitem'));

describe('the People view', () => {
    it('opens the menu outside the view, which would clip it', async () => {
        const { container } = await openPeople();
        fireEvent.contextMenu(screen.getByText('Mia'));
        expect(container.contains(screen.getByRole('menu', { name: 'Mia' }))).toBe(false);
    });

    it('hides a person with the button and does not filter by them', async () => {
        const { user, onPeopleChanged, onShow } = await openPeople();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Hide from filter' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(1, true);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
        expect(onShow).not.toHaveBeenCalled();
        expect(screen.queryByRole('menu')).toBeNull();
    });

    it.each([
        ['Mia', 'Person 2'],
        ['Person 2', 'Mia'],
    ])('keeps the name that the user gave when merging %s with %s', async (first, second) => {
        const { user, onPeopleChanged } = await openPeople();
        await user.click(menuButton(first));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(screen.getByText(/^Choose who to merge with/).textContent).toContain(first);
        await user.click(screen.getByText(second)); // The name works as well as the picture.
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: 'Merge as Person 2' })).toBeNull();
        await user.click(screen.getByRole('button', { name: 'Merge as Mia' }));
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(2, 1);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
        expect(screen.queryByText(/^Choose who to merge with/)).toBeNull();
    });

    it.each([
        ['Mia', 2, 1],
        ['Noah', 1, 2],
    ])('asks which name to keep when the user gave both, and keeps %s', async (kept, gone, survivor) => {
        const { user } = await openPeople([person(1, 'Mia'), person(2, 'Noah')]);
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Noah'));
        expect(screen.getByRole('alertdialog', { name: 'Merge Mia and Noah?' }).textContent).toContain('Choose the name');
        await user.click(screen.getByRole('button', { name: `Merge as ${kept}` }));
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(gone, survivor);
    });

    it('takes the latest merge back', async () => {
        vi.mocked(App.UndoFaceMerge).mockResolvedValue();
        const { user, onPeopleChanged } = await openPeople([person(1, 'Mia'), person(2, 'Noah')]);
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Noah'));
        await user.click(screen.getByRole('button', { name: 'Merge as Noah' }));
        await user.click(await screen.findByRole('button', { name: 'Undo' }));
        expect(App.UndoFaceMerge).toHaveBeenCalledExactlyOnceWith(2);
        await waitFor(() => expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull());
        expect(onPeopleChanged).toHaveBeenCalledTimes(2);
    });

    it('offers to undo a merge of an earlier visit', async () => {
        vi.mocked(App.GetLatestFaceMerge).mockResolvedValue({ into: 2, name: 'Noah' });
        vi.mocked(App.UndoFaceMerge).mockResolvedValue();
        const { user } = await openPeople();
        expect(await screen.findByText('Merged Noah')).toBeTruthy();
        vi.mocked(App.GetLatestFaceMerge).mockResolvedValue({ into: 0, name: '' });
        await user.click(screen.getByRole('button', { name: 'Undo' }));
        expect(App.UndoFaceMerge).toHaveBeenCalledExactlyOnceWith(2);
        await waitFor(() => expect(screen.queryByText('Merged Noah')).toBeNull());
    });

    it('drops the merge of a folder that is no longer shown', async () => {
        let answer: (merge: { into: number; name: string }) => void = () => {};
        vi.mocked(App.GetLatestFaceMerge).mockImplementation(dir => (dir === '/photos'
            ? new Promise(done => { answer = done; }) as ReturnType<typeof App.GetLatestFaceMerge>
            : Promise.resolve({ into: 0, name: '' })));
        const { rerender, props } = await openPeople();
        rerender({ ...props, currentDir: '/other' });
        await waitFor(() => expect(App.GetLatestFaceMerge).toHaveBeenCalledWith('/other'));
        await act(async () => answer({ into: 2, name: 'Noah' }));
        expect(screen.queryByText('Merged Noah')).toBeNull();
    });

    it('says who asked on the merge an assistant opened, and not on the person\'s own', async () => {
        const { user, rerender, props } = await openPeople();
        rerender({ ...props, asked: { kind: 'merge', people: [1, 2], askedBy: 'Claude' } });
        expect(screen.getByRole('alertdialog').textContent).toContain('Claude asked for this.');
        await user.click(screen.getByRole('button', { name: 'Cancel' }));
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Person 2'));
        expect(screen.getByRole('alertdialog').textContent).not.toContain('asked for this');
    });

    it('starts what an assistant asks for and leaves the person to finish it', async () => {
        const people = [person(1, 'Person 1'), person(2, 'Noah')];
        const { user, rerender, props } = await openPeople(people);
        rerender({ ...props, asked: { kind: 'name', people: [1], name: 'Mia' } });
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(screen.getByText('Name Person 1 “Mia”?')).toBeTruthy();
        // Clicking anywhere else, as on "Decline" in the card, saves nothing.
        await user.click(document.body);
        await user.tab();
        expect(App.RenameFaceCluster).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: 'Name' }));
        expect(App.RenameFaceCluster).toHaveBeenCalledExactlyOnceWith(1, 'Mia');

        rerender({ ...props, asked: { kind: 'hide', people: [2] } });
        expect(App.HideFaceCluster).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: 'Hide' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(2, true);

        rerender({ ...props, asked: { kind: 'merge', people: [1, 2] } });
        expect(screen.getByRole('alertdialog').textContent).toContain('Noah');
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
    });

    it('merges with the keyboard', async () => {
        const { user } = await openPeople();
        menuButton('Mia').focus();
        await user.keyboard('{Enter}');
        await menuTakesFocus();
        await user.keyboard('{ArrowDown}{Enter}');
        expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Merge with Person 2' }));
        await user.keyboard('{Enter}');
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Cancel'));
        await user.tab();
        await user.keyboard('{Enter}');
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(2, 1);
        expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Filter by Mia' }));
    });

    it('drops the merge on Escape and returns to the person', async () => {
        const { user } = await openPeople();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Person 2'));
        await user.keyboard('{Escape}');
        expect(screen.queryByRole('alertdialog')).toBeNull();
        expect(screen.queryByText(/^Choose who to merge with/)).toBeNull();
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
        expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Filter by Mia' }));
    });

    it('keeps the photo shortcuts off, and closes on Escape once nothing is above it', async () => {
        const { user, onClose } = await openPeople();
        expect(isShortcutBlocked(new KeyboardEvent('keydown', { key: 's' }))).toBe(true);
        await user.click(menuButton('Mia'));
        await user.keyboard('{Escape}');
        expect(onClose).not.toHaveBeenCalled();
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledOnce();
    });

    it('leaves a name as it was on Escape, and stays open', async () => {
        const { user, onClose } = await openPeople();
        await user.click(screen.getByRole('button', { name: 'Mia' }));
        await user.keyboard('x{Escape}');
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(App.RenameFaceCluster).not.toHaveBeenCalled();
        expect(onClose).not.toHaveBeenCalled();
    });

    it('shows the photos of the person whose face is pressed', async () => {
        const { user, onShow } = await openPeople();
        await user.click(screen.getByRole('button', { name: 'Filter by Mia' }));
        expect(onShow).toHaveBeenCalledExactlyOnceWith(1);
    });

    it('lists named people first, then by the number of photos', async () => {
        const { container } = await openPeople([
            { ...person(1, 'Person 1'), count: 9 }, person(2, 'Zoe'), { ...person(4, 'Person 4'), count: 20 }, { ...person(5, 'Ana'), count: 5 },
        ]);
        expect([...container.querySelectorAll('[data-person]')].map(e => e.getAttribute('data-person'))).toEqual(['5', '2', '4', '1']);
    });

    it('lists the photos of one person best first, with what the AI noted', async () => {
        vi.mocked(App.GetVLMRankingsForFolder).mockResolvedValue([{
            groupLabel: 'Mia', explanation: 'Judged by the eyes.',
            rankings: [{ photoPath: '/photos/b.jpg', rank: 2, notes: 'Blinks' }, { photoPath: '/photos/a.jpg', rank: 1, notes: '<b>Best</b>' }],
        }] as never);
        const { user, onShowPhoto, onClose } = await openPeople();
        await user.click(await screen.findByRole('button', { name: 'Best first: Mia' }));
        expect(screen.getAllByRole('listitem').map(item => item.textContent)).toEqual(['1a.jpg<b>Best</b>', '2b.jpgBlinks']);
        await user.click(screen.getByText('a.jpg'));
        expect(onShowPhoto).toHaveBeenCalledExactlyOnceWith(1, '/photos/a.jpg');
        await user.keyboard('{Escape}');
        expect(screen.getByRole('button', { name: 'Filter by Mia' })).toBeTruthy();
        expect(onClose).not.toHaveBeenCalled();
    });

    // The tests have no layout. The row has a fixed height in the stylesheet, so the
    // people below it stay where they are as long as nothing is added above them.
    it('adds nothing above the people when a merge starts', async () => {
        const { user, container } = await openPeople();
        const above = () => {
            const section = container.querySelector('[data-notice]')!.parentElement!;
            return Array.from(section.children).map(child => child.className);
        };
        const before = above();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(screen.getByText(/^Choose who to merge with/)).toBeTruthy();
        expect(above()).toEqual(before);
    });

    it('can cancel a merge', async () => {
        const { user } = await openPeople();
        await user.click(menuButton('Person 2'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByRole('button', { name: 'Cancel' }));
        await user.click(screen.getByText('Mia'));
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
    });

    it('renames a person with the keyboard', async () => {
        const { user } = await openPeople();
        menuButton('Person 2').focus();
        await user.keyboard('{Enter}');
        await menuTakesFocus();
        expect(document.activeElement?.textContent).toBe('Rename');
        await user.keyboard('{Enter}');
        // The old name is selected, so typing replaces it.
        await user.keyboard('Noah{Enter}');
        expect(App.RenameFaceCluster).toHaveBeenCalledWith(2, 'Noah');
    });

    it('moves through the menu with the arrow keys, which do not reach the photos', async () => {
        const { user } = await openPeople();
        await user.click(menuButton('Mia'));
        await menuTakesFocus();
        const photoShortcuts = vi.fn();
        window.addEventListener('keydown', photoShortcuts);
        await user.keyboard('{ArrowUp}');
        window.removeEventListener('keydown', photoShortcuts);
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Hide from filter'));
        expect(photoShortcuts).not.toHaveBeenCalled();
    });

    it('closes the menu on Escape and on a click elsewhere', async () => {
        const { user } = await openPeople();
        await user.click(menuButton('Mia'));
        await user.keyboard('{Escape}');
        expect(screen.queryByRole('menu')).toBeNull();
        expect(document.activeElement).toBe(menuButton('Mia'));
        await user.click(menuButton('Mia'));
        await user.click(document.body);
        expect(screen.queryByRole('menu')).toBeNull();
    });

    it('gives the focus back to a button that was clicked without getting it, as in WebKit', async () => {
        const { user } = await openPeople();
        const opener = menuButton('Mia');
        fireEvent.pointerDown(opener);
        fireEvent.click(opener);
        await menuTakesFocus();

        await user.keyboard('{Escape}');

        await waitFor(() => expect(document.activeElement).toBe(opener));
    });

    it('gives the focus back from the menu of a right click', async () => {
        const { user } = await openPeople();
        const chip = screen.getByRole('button', { name: 'Filter by Mia' });
        chip.focus();
        fireEvent.contextMenu(screen.getByText('Mia'));
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Rename'));
        await user.keyboard('{Escape}');
        expect(document.activeElement).toBe(chip);
    });

    it('shows a hidden person again', async () => {
        const { user, onPeopleChanged } = await openPeople();
        await user.click(screen.getByRole('button', { name: 'Hidden people (1)' }));
        await user.click(screen.getByRole('button', { name: 'Show Stranger again' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(3, false);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
    });
});
