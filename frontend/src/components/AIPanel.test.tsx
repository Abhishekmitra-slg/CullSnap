import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { isShortcutBlocked } from '../shortcuts';
import AIPanel from './AIPanel';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);
beforeEach(() => {
    vi.mocked(App.RenameFaceCluster).mockResolvedValue();
    vi.mocked(App.MergeFaceClusters).mockResolvedValue();
    vi.mocked(App.HideFaceCluster).mockResolvedValue();
    vi.mocked(App.GetPersonPicture).mockResolvedValue('');
    vi.mocked(App.GetStaleVLMStatus).mockResolvedValue({} as never);
});

const person = (id: number, label: string) => ({ id, label, count: 2, thumbnail: `/${id}.jpg` });

async function openFaces(clusters = [person(1, 'Mia'), person(2, 'Person 2')]) {
    const onPeopleChanged = vi.fn();
    const onFilterByFace = vi.fn();
    const panel = (visible: boolean) => (
        <AIPanel
            visible={visible}
            currentDir="/photos"
            onClose={vi.fn()}
            activePhotoPath=""
            analysisProgress={null}
            isAnalyzing={false}
            clusters={clusters}
            hiddenPeople={[person(3, 'Stranger')]}
            aiScores={{}}
            faceFilter={[]}
            onFilterByFace={onFilterByFace}
            onPeopleChanged={onPeopleChanged}
            onSortByScore={vi.fn()}
            onMinQuality={vi.fn()}
            onHasFacesFilter={vi.fn()}
            providerName="Local"
            providerReady
            onOpenSettings={vi.fn()}
        />
    );
    const { container, rerender } = render(panel(true));
    const user = userEvent.setup();
    await user.click(screen.getByText(/^Faces/));
    return { user, container, onPeopleChanged, onFilterByFace, showPanel: (visible: boolean) => rerender(panel(visible)) };
}

const menuButton = (label: string) => screen.getByRole('button', { name: `Rename, merge or hide ${label}` });

const menuTakesFocus = () => waitFor(() => expect(document.activeElement?.getAttribute('role')).toBe('menuitem'));

describe('people in the AIPanel', () => {
    it('opens the menu outside the panel, which would clip it', async () => {
        const { container } = await openFaces();
        fireEvent.contextMenu(screen.getByText('Mia'));
        expect(container.contains(screen.getByRole('menu', { name: 'Mia' }))).toBe(false);
    });

    it('hides a person with the button and does not filter by them', async () => {
        const { user, onPeopleChanged, onFilterByFace } = await openFaces();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Hide from filter' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(1, true);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
        expect(onFilterByFace).not.toHaveBeenCalled();
        expect(screen.queryByRole('menu')).toBeNull();
    });

    it.each([
        ['Mia', 'Person 2'],
        ['Person 2', 'Mia'],
    ])('keeps the name that the user gave when merging %s with %s', async (first, second) => {
        const { user, onPeopleChanged } = await openFaces();
        await user.click(menuButton(first));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(screen.getByRole('status').textContent).toContain(first);
        await user.click(screen.getByText(second)); // The name works as well as the picture.
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: 'Merge as Person 2' })).toBeNull();
        await user.click(screen.getByRole('button', { name: 'Merge as Mia' }));
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(2, 1);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
        expect(screen.queryByRole('status')).toBeNull();
    });

    it.each([
        ['Mia', 2, 1],
        ['Noah', 1, 2],
    ])('asks which name to keep when the user gave both, and keeps %s', async (kept, gone, survivor) => {
        const { user } = await openFaces([person(1, 'Mia'), person(2, 'Noah')]);
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Noah'));
        expect(screen.getByRole('alertdialog', { name: 'Merge Mia and Noah?' }).textContent).toContain('Choose the name');
        await user.click(screen.getByRole('button', { name: `Merge as ${kept}` }));
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(gone, survivor);
    });

    it('merges with the keyboard', async () => {
        const { user } = await openFaces();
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
        const { user } = await openFaces();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByText('Person 2'));
        await user.keyboard('{Escape}');
        expect(screen.queryByRole('alertdialog')).toBeNull();
        expect(screen.queryByRole('status')).toBeNull();
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
        expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Filter by Mia' }));
    });

    it('blocks the photo shortcuts while it asks, and does not wait behind a closed panel', async () => {
        const { user, showPanel } = await openFaces();
        const key = new KeyboardEvent('keydown', { key: 's' });
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(isShortcutBlocked(key)).toBe(false);
        await user.click(screen.getByText('Person 2'));
        expect(isShortcutBlocked(key)).toBe(true);
        showPanel(false);
        expect(isShortcutBlocked(key)).toBe(false);
        showPanel(true);
        expect(screen.queryByRole('alertdialog')).toBeNull();
        expect(screen.queryByRole('status')).toBeNull();
    });

    // The tests have no layout. The row has a fixed height in the stylesheet, so the
    // people below it stay where they are as long as nothing is added above them.
    it('adds nothing above the people when a merge starts', async () => {
        const { user, container } = await openFaces();
        const above = () => {
            const section = container.querySelector('.face-notice')!.parentElement!;
            return Array.from(section.children).map(child => child.className);
        };
        const before = above();
        await user.click(menuButton('Mia'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(screen.getByRole('status')).toBeTruthy();
        expect(above()).toEqual(before);
    });

    it('can cancel a merge', async () => {
        const { user } = await openFaces();
        await user.click(menuButton('Person 2'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(screen.getByRole('button', { name: 'Cancel' }));
        await user.click(screen.getByText('Mia'));
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
    });

    it('renames a person with the keyboard', async () => {
        const { user } = await openFaces();
        menuButton('Person 2').focus();
        await user.keyboard('{Enter}');
        await menuTakesFocus();
        expect(document.activeElement?.textContent).toBe('Rename');
        await user.keyboard('{Enter}');
        const input = screen.getByRole('textbox');
        await user.clear(input);
        await user.type(input, 'Noah{Enter}');
        expect(App.RenameFaceCluster).toHaveBeenCalledWith(2, 'Noah');
    });

    it('moves through the menu with the arrow keys, which do not reach the photos', async () => {
        const { user } = await openFaces();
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
        const { user } = await openFaces();
        await user.click(menuButton('Mia'));
        await user.keyboard('{Escape}');
        expect(screen.queryByRole('menu')).toBeNull();
        expect(document.activeElement).toBe(menuButton('Mia'));
        await user.click(menuButton('Mia'));
        await user.click(document.body);
        expect(screen.queryByRole('menu')).toBeNull();
    });

    it('gives the focus back from the menu of a right click', async () => {
        const { user } = await openFaces();
        const chip = screen.getByRole('button', { name: 'Filter by Mia' });
        chip.focus();
        fireEvent.contextMenu(screen.getByText('Mia'));
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Rename'));
        await user.keyboard('{Escape}');
        expect(document.activeElement).toBe(chip);
    });

    it('shows a hidden person again', async () => {
        const { user, onPeopleChanged } = await openFaces();
        await user.click(screen.getByRole('button', { name: 'Hidden people (1)' }));
        await user.click(screen.getByRole('button', { name: 'Show Stranger again' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(3, false);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
    });
});
