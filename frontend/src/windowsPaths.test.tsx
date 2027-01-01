import { fireEvent, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { model } from '../wailsjs/go/models';
import * as App from '../wailsjs/go/app/App';
import { PeopleView } from './people/PeopleView';
import { Activity } from './shell/Activity';
import { PhotoGrid } from './grid/PhotoGrid';
import { SourceList } from './shell/SourceList';

const events = vi.hoisted(() => new Map<string, (data: unknown) => void>());

vi.mock('../wailsjs/runtime/runtime', () => ({
    EventsOn: (name: string, handler: (data: unknown) => void) => {
        events.set(name, handler);
        return () => events.delete(name);
    },
    OnFileDrop: () => {},
    OnFileDropOff: () => {},
}));
vi.mock('../wailsjs/go/app/App');
vi.mock('./mediaURL', () => ({ mediaURL: (path: string) => path }));
// jsdom has no layout, so the real virtualizer renders no rows.
vi.mock('@tanstack/react-virtual', () => ({
    defaultRangeExtractor: () => [0],
    useVirtualizer: () => ({
        getTotalSize: () => 176,
        getVirtualItems: () => [{ index: 0, key: 0, start: 0, size: 176 }],
        scrollToIndex: () => {},
        measure: () => {},
    }),
}));

const folder = 'C:\\Users\\a\\Pictures\\Trip';
const file = `${folder}\\IMG_1.jpg`;
const photo = model.Photo.createFrom({ Path: file, ThumbnailPath: file });

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        disconnect() {}
    });
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

describe('Windows paths', () => {
    it('shows file names in the grid, duplicates included', () => {
        render(
            <PhotoGrid
                photos={[photo]}
                duplicateGroups={[[model.Photo.createFrom({ Path: `${folder}\\IMG_2.jpg` })]]}
                picked={new Set()}
                rejected={new Set()}
                exported={new Set()}
                currentPath=""
                cellSize={160}
                onPhotoClick={vi.fn()}
                ratings={{}}
                onRate={vi.fn()}
            />,
        );
        expect(screen.getByAltText('IMG_1.jpg')).toBeTruthy();
        expect(screen.getByAltText('IMG_2.jpg')).toBeTruthy();
    });

    it('shows folder names in the sidebar', async () => {
        vi.mocked(App.GetRecentFolders).mockResolvedValue(['D:\\Shoots\\Wedding']);
        render(
            <SourceList
                currentDir={folder}
                onOpenDir={vi.fn()}
                onChooseFolder={vi.fn()}
                onOpenCloud={vi.fn()}
                people={[]}
                filteredPeople={[]}
                onShowPerson={vi.fn()}
                onShowPeople={vi.fn()}
                entries={[]}
                onOpenGuide={vi.fn()}
                onOpenSettings={vi.fn()}
            />,
        );
        expect(await screen.findByText('Wedding')).toBeTruthy();
    });

    it('shows the folder of a job by its name', async () => {
        vi.mocked(App.GetJobs).mockResolvedValue([
            { id: 1, kind: 'export', dir: folder, done: 1, total: 1, unit: 'photos', step: '', state: 'done', message: '', canStop: false, started: 1, ended: 2 },
        ] as never);
        render(<Activity notes={{}} />);
        expect(await screen.findByText('Trip')).toBeTruthy();
    });

    it('loads rankings for the open folder and shows file names', async () => {
        vi.mocked(App.GetPersonPicture).mockResolvedValue('');
        vi.mocked(App.GetVLMRankingsForFolder).mockResolvedValue([
            { id: 1, groupLabel: 'Person 1', photoCount: 1, rankings: [{ photoPath: file, rank: 1, score: 0.9 }] },
        ] as never);
        render(
            <PeopleView
                currentDir={folder}
                isAnalyzing={false}
                people={[{ id: 1, label: 'Person 1', count: 1, thumbnail: '' }]}
                hiddenPeople={[]}
                scores={{}}
                filtered={[]}
                onShow={vi.fn()}
                onShowPhoto={vi.fn()}
                pictureOf={path => path}
                onPeopleChanged={vi.fn()}
                onClose={vi.fn()}
            />,
        );
        await waitFor(() => expect(App.GetVLMRankingsForFolder).toHaveBeenCalledWith(folder));
        fireEvent.click(await screen.findByRole('button', { name: 'Best first: Person 1' }));
        expect(await screen.findByText('IMG_1.jpg')).toBeTruthy();
    });
});
