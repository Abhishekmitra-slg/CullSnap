import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { model } from '../wailsjs/go/models';
import * as App from '../wailsjs/go/app/App';
import AIPanel from './components/AIPanel';
import { AIProgressModal } from './components/AIProgressModal';
import { Grid } from './components/Grid';
import { Sidebar } from './components/Sidebar';

const events = vi.hoisted(() => new Map<string, (data: unknown) => void>());

vi.mock('../wailsjs/runtime/runtime', () => ({
    EventsOn: (name: string, handler: (data: unknown) => void) => {
        events.set(name, handler);
        return () => events.delete(name);
    },
}));
vi.mock('../wailsjs/go/app/App');
vi.mock('./mediaURL', () => ({ mediaURL: (path: string) => path }));
// jsdom has no layout, so the real virtualizer renders no rows.
vi.mock('@tanstack/react-virtual', () => ({
    useVirtualizer: () => ({
        getTotalSize: () => 176,
        getVirtualItems: () => [{ index: 0, key: 0, start: 0, size: 176 }],
        scrollToIndex: () => {},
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
            <Grid
                photos={[photo]}
                duplicateGroups={[[model.Photo.createFrom({ Path: `${folder}\\IMG_2.jpg` })]]}
                selectedPaths={new Set()}
                exportedPaths={new Set()}
                activePhotoPath=""
                onPhotoClick={vi.fn()}
                ratings={{}}
                onRatingChange={vi.fn()}
            />,
        );
        expect(screen.getByAltText('IMG_1.jpg')).toBeTruthy();
        expect(screen.getByAltText('IMG_2.jpg')).toBeTruthy();
    });

    it('shows folder names in the sidebar', async () => {
        vi.mocked(App.GetRecentFolders).mockResolvedValue(['D:\\Shoots\\Wedding']);
        render(
            <Sidebar
                currentDir={folder}
                photosCount={1}
                selectedCount={0}
                onOpenFolder={vi.fn()}
                onLoadDir={vi.fn()}
                onDeduplicate={vi.fn()}
                duplicateUndoCount={0}
                onUndoDuplicateMove={vi.fn()}
                isDeduplicating={false}
                photos={[photo]}
                selectedPaths={new Set()}
                onExportComplete={vi.fn()}
                theme="dark"
                onThemeChange={vi.fn()}
                dedupCompleted={false}
                duplicateCount={0}
                onOpenSettings={vi.fn()}
                onOpenAbout={vi.fn()}
                onOpenHelp={vi.fn()}
                onOpenCloud={vi.fn()}
            />,
        );
        expect(screen.getByText('📂 Trip')).toBeTruthy();
        expect(await screen.findByText('Wedding')).toBeTruthy();
    });

    it('shows the file name of the photo being described', () => {
        render(<AIProgressModal visible startError="" onClose={vi.fn()} onComplete={vi.fn()} />);
        act(() => {
            events.get('ai:step-started')?.({ step: 'describe', total: 1 });
            events.get('ai:photo-described')?.({ photoPath: file, explanation: 'A beach' });
        });
        expect(screen.getByText('IMG_1.jpg')).toBeTruthy();
    });

    it('loads rankings for the open folder and shows file names', async () => {
        const sub = `${folder}\\day2\\IMG_9.jpg`;
        vi.mocked(App.GetPhotoAIScore).mockResolvedValue(null as never);
        vi.mocked(App.GetVLMScoresForPhoto).mockResolvedValue(null as never);
        vi.mocked(App.GetStaleVLMStatus).mockResolvedValue({ stale: false } as never);
        vi.mocked(App.GetVLMRankingsForFolder).mockResolvedValue([
            { id: 1, groupLabel: 'Person 1', photoCount: 1, rankings: [{ photoPath: file, rank: 1, score: 0.9 }] },
        ] as never);
        render(
            <AIPanel
                visible
                currentDir={folder}
                onClose={vi.fn()}
                activePhotoPath=""
                analysisProgress={null}
                isAnalyzing={false}
                clusters={[]}
                hiddenPeople={[]}
                // The first score is from a subfolder, which is not the open folder.
                aiScores={{ [sub]: { score: 0.5, faceCount: 0 } }}
                faceFilter={[]}
                onFilterByFace={vi.fn()}
                onPeopleChanged={vi.fn()}
                onSortByScore={vi.fn()}
                onMinQuality={vi.fn()}
                onHasFacesFilter={vi.fn()}
                providerName="Local"
                providerReady
                onOpenSettings={vi.fn()}
            />,
        );
        await waitFor(() => expect(App.GetVLMRankingsForFolder).toHaveBeenCalledWith(folder));
        screen.getByRole('button', { name: /rankings/i }).click();
        expect(await screen.findByText('IMG_1.jpg')).toBeTruthy();
    });
});
