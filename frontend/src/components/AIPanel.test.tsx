import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import AIPanel from './AIPanel';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);
beforeEach(() => {
    vi.mocked(App.RenameFaceCluster).mockResolvedValue();
    vi.mocked(App.MergeFaceClusters).mockResolvedValue();
    vi.mocked(App.HideFaceCluster).mockResolvedValue();
    vi.mocked(App.GetStaleVLMStatus).mockResolvedValue({} as never);
});

const person = (id: number, label: string) => ({ id, label, count: 2, thumbnail: `/${id}.jpg` });

async function openFaces() {
    const onPeopleChanged = vi.fn();
    const onFilterByFace = vi.fn();
    const { container } = render(
        <AIPanel
            visible
            onClose={vi.fn()}
            activePhotoPath=""
            analysisProgress={null}
            isAnalyzing={false}
            clusters={[person(1, 'Mia'), person(2, 'Person 2')]}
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
        />,
    );
    const user = userEvent.setup();
    await user.click(screen.getByText(/^Faces/));
    return { user, container, onPeopleChanged, onFilterByFace };
}

const menuButton = (label: string) => screen.getByRole('button', { name: `Rename, merge or hide ${label}` });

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

    it('merges into the person clicked next, also on their name', async () => {
        const { user, onPeopleChanged } = await openFaces();
        await user.click(menuButton('Person 2'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        expect(screen.getByRole('status').textContent).toContain('Person 2');
        await user.click(screen.getByText('Mia'));
        expect(App.MergeFaceClusters).toHaveBeenCalledExactlyOnceWith(2, 1);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
        expect(screen.queryByRole('status')).toBeNull();
    });

    it('can cancel a merge', async () => {
        const { user } = await openFaces();
        await user.click(menuButton('Person 2'));
        await user.click(screen.getByRole('menuitem', { name: 'Merge with...' }));
        await user.click(within(screen.getByRole('status')).getByRole('button', { name: 'Cancel' }));
        await user.click(screen.getByText('Mia'));
        expect(App.MergeFaceClusters).not.toHaveBeenCalled();
    });

    it('renames a person with the keyboard', async () => {
        const { user } = await openFaces();
        menuButton('Person 2').focus();
        await user.keyboard('{Enter}');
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
        const photoShortcuts = vi.fn();
        window.addEventListener('keydown', photoShortcuts);
        await user.keyboard('{ArrowUp}');
        window.removeEventListener('keydown', photoShortcuts);
        expect(document.activeElement?.textContent).toBe('Hide from filter');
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

    it('shows a hidden person again', async () => {
        const { user, onPeopleChanged } = await openFaces();
        await user.click(screen.getByRole('button', { name: 'Hidden people (1)' }));
        await user.click(screen.getByRole('button', { name: 'Show Stranger again' }));
        expect(App.HideFaceCluster).toHaveBeenCalledExactlyOnceWith(3, false);
        await waitFor(() => expect(onPeopleChanged).toHaveBeenCalledOnce());
    });
});
