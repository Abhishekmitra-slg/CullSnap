import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {AppConfig, ExportContents, ExportPlace, ExportResult, Photo, type ExportOptions} from '../backend';
import { ExportFailuresModal } from '../components/ExportFailuresModal';
import { alongText } from './alongText';
import { ExportSheet } from './ExportSheet';
import { useExportSheet, type ExportChoices } from './useExportSheet';

vi.mock('../../wailsjs/go/app/App');

const onComplete = vi.fn();
const photo = (name: string) => Photo.createFrom({ Path: `/in/${name}` });

const count = (files: number, bytes = files * 1e6) => ({ files, bytes });
// One .xmp file and two Live Photo videos come along, and three RAW files are there.
const estimateFor = (paths: string[], options: ExportOptions) => ExportContents.createFrom({
    picked: count(paths.length),
    sidecars: count(options.sidecars ? 1 : 0),
    liveVideos: count(options.liveVideo ? 2 : 0),
    raws: count(options.raw ? 3 : 0),
});

function Screen({ choices }: { choices: ExportChoices }) {
    const exporting = useExportSheet(onComplete);
    return (
        <>
            <button onClick={() => void exporting.open(choices)}>open</button>
            {exporting.sheet && (
                <ExportSheet
                    sheet={exporting.sheet}
                    onChoose={exporting.choose}
                    onRename={exporting.rename}
                    onChooseDestination={() => void exporting.chooseDestination()}
                    onSwitch={exporting.setSwitch}
                    onConfirm={exporting.confirm}
                    onClose={exporting.close}
                />
            )}
            {exporting.problem && (
                <ExportFailuresModal {...exporting.problem} onRetry={exporting.retry} onClose={exporting.dismissProblem} />
            )}
        </>
    );
}

const place = (more: object = {}) =>
    ExportPlace.createFrom({ destination: '/out', folderExists: false, freeBytes: -1, ...more });
const result = (more: object) => ExportResult.createFrom({ exported: [], failures: [], ...more });

beforeEach(() => {
    vi.mocked(backend.GetAppConfig).mockResolvedValue(
        AppConfig.createFrom({ exportSidecars: true, exportLiveVideo: true, exportRAW: false }));
    vi.mocked(backend.GetExportPlace).mockResolvedValue(place());
    vi.mocked(backend.EstimateExport).mockImplementation((paths, options) =>
        Promise.resolve(estimateFor(paths, options)) as ReturnType<typeof backend.EstimateExport>);
    vi.mocked(backend.SetSetting).mockResolvedValue(undefined);
    vi.mocked(backend.ExportPhotos).mockResolvedValue(result({ exported: ['/in/a.jpg', '/in/b.jpg'] }));
});

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

async function openSheet(choices: Partial<ExportChoices> = {}) {
    const user = userEvent.setup();
    render(<Screen choices={{ picked: [photo('a.jpg'), photo('b.jpg')], selected: [], shown: [], ...choices }} />);
    await user.click(screen.getByRole('button', { name: 'open' }));
    await screen.findByRole('dialog', { name: 'Export' });
    return user;
}

const sheetText = () => screen.getByRole('dialog').textContent ?? '';
const confirm = () => screen.getByRole('button', { name: 'Export' }) as HTMLButtonElement;
const ready = () => waitFor(() => expect(confirm().disabled).toBe(false));

describe('the export sheet', () => {
    it('says what is exported, what comes along and what stays behind', async () => {
        await openSheet();

        await waitFor(() => expect(sheetText()).toContain('5 files, 5 MB'));
        expect(sheetText()).toContain('2 picked photos');
        expect(sheetText()).toContain('3 RAW files of these photos stay behind.');
        expect(sheetText()).not.toContain('stays');
        expect((screen.getByRole('checkbox', { name: /RAW files/ }) as HTMLInputElement).checked).toBe(false);
    });

    it('counts again after a switch, and saves the choice', async () => {
        const user = await openSheet();
        await waitFor(() => expect(sheetText()).toContain('5 files'));

        await user.click(screen.getByRole('checkbox', { name: /RAW files/ }));

        await waitFor(() => expect(sheetText()).toContain('8 files'));
        expect(backend.SetSetting).toHaveBeenCalledWith('exportRAW', 'true');
    });

    it('drops an answer that a newer question has overtaken', async () => {
        const waiting: Array<() => void> = [];
        vi.mocked(backend.EstimateExport).mockImplementation((paths, options) => new Promise(resolve => {
            waiting.push(() => resolve(estimateFor(paths, options)));
        }) as ReturnType<typeof backend.EstimateExport>);
        const user = await openSheet();
        await waitFor(() => expect(waiting).toHaveLength(1));

        await user.click(screen.getByRole('checkbox', { name: /RAW files/ }));
        await waitFor(() => expect(waiting).toHaveLength(2));
        // The newer question is answered first, then the older one.
        for (const at of [1, 0]) await act(async () => waiting[at]());
        for (let next = 2; next < waiting.length; next++) await act(async () => waiting[next]());

        expect(sheetText()).toContain('8 files');
    });

    it('asks what to export when nothing is picked, and does not choose itself', async () => {
        const user = await openSheet({ picked: [], selected: [photo('a.jpg'), photo('b.jpg')], shown: [photo('a.jpg')] });
        await waitFor(() => expect(backend.GetExportPlace).toHaveBeenCalled());
        expect(confirm().disabled).toBe(true);
        expect(backend.EstimateExport).not.toHaveBeenCalled();

        await user.click(screen.getByRole('radio', { name: '2 selected photos' }));
        await ready();
    });

    it('takes the picks at first and offers the others beside them', async () => {
        const user = await openSheet({ shown: [photo('a.jpg'), photo('b.jpg'), photo('c.jpg')] });
        expect((screen.getByRole('radio', { name: '2 picked photos' }) as HTMLInputElement).checked).toBe(true);
        expect(screen.queryByRole('radio', { name: /selected/ })).toBeNull();

        await user.click(screen.getByRole('radio', { name: '3 shown photos' }));
        await ready();
        await user.click(confirm());

        expect(vi.mocked(backend.ExportPhotos).mock.calls[0][0]).toHaveLength(3);
    });

    it('needs a destination and a folder name', async () => {
        vi.mocked(backend.GetExportPlace).mockImplementation(dir =>
            Promise.resolve(place({ destination: dir })) as ReturnType<typeof backend.GetExportPlace>);
        vi.mocked(backend.SelectExportDirectory).mockResolvedValue('/drive');
        const user = await openSheet();
        await screen.findByText('No destination chosen yet');
        expect(confirm().disabled).toBe(true);

        await user.click(screen.getByRole('button', { name: 'Choose…' }));
        await ready();
        await user.clear(screen.getByRole('textbox', { name: 'Folder name' }));
        expect(confirm().disabled).toBe(true);
    });

    it('says that an existing folder is added to, and warns about space without refusing', async () => {
        vi.mocked(backend.GetExportPlace).mockResolvedValue(place({ folderExists: true, freeBytes: 1000 }));
        await openSheet();

        await screen.findByText('Files are added, nothing is replaced.');
        expect((await screen.findByRole('alert')).textContent).toContain('may not fit');
        await ready();
    });

    it('exports to the folder and reports the result', async () => {
        const user = await openSheet();
        await ready();
        await user.clear(screen.getByRole('textbox', { name: 'Folder name' }));
        await user.type(screen.getByRole('textbox', { name: 'Folder name' }), 'Trip');
        await user.click(confirm());

        expect(backend.ExportPhotos).toHaveBeenCalledWith([photo('a.jpg'), photo('b.jpg')], '/out', 'Trip',
            expect.objectContaining({ sidecars: true, liveVideo: true, raw: false }));
        expect(screen.queryByRole('dialog')).toBeNull();
        await waitFor(() => expect(onComplete).toHaveBeenCalled());
    });

    it('exports what the sheet shows, also when the choice could not be saved', async () => {
        vi.mocked(backend.SetSetting).mockRejectedValue('the disk is full');
        const user = await openSheet();
        await user.click(screen.getByRole('checkbox', { name: /RAW files/ }));
        await ready();
        await user.click(confirm());

        expect(vi.mocked(backend.ExportPhotos).mock.calls[0][3]).toMatchObject({ raw: true });
    });

    it('does not export to a folder that can’t be found', async () => {
        vi.mocked(backend.GetExportPlace).mockResolvedValue(place({ missing: true }));
        await openSheet();

        expect((await screen.findByRole('alert')).textContent).toContain('can’t be found');
        expect(confirm().disabled).toBe(true);
    });

    it('says that counting failed, and still exports', async () => {
        vi.mocked(backend.EstimateExport).mockRejectedValue('no');
        await openSheet();

        await waitFor(() => expect(sheetText()).toContain('could not be counted'));
        await ready();
    });

    it('forgets the destination of a cancelled sheet', async () => {
        vi.mocked(backend.SelectExportDirectory).mockResolvedValue('/cancelled');
        vi.mocked(backend.GetExportPlace).mockImplementation(dir =>
            Promise.resolve(place({ destination: dir })) as ReturnType<typeof backend.GetExportPlace>);
        const user = await openSheet();
        await user.click(screen.getByRole('button', { name: 'Choose…' }));
        await waitFor(() => expect(sheetText()).toContain('/cancelled'));
        await user.click(screen.getByRole('button', { name: 'Cancel' }));

        // The next answer has not arrived yet.
        vi.mocked(backend.GetExportPlace).mockReturnValue(new Promise(() => {}) as ReturnType<typeof backend.GetExportPlace>);
        await user.click(screen.getByRole('button', { name: 'open' }));
        await screen.findByRole('dialog', { name: 'Export' });

        expect(sheetText()).not.toContain('/cancelled');
        expect(confirm().disabled).toBe(true);
    });

    it('tries the failed files again, in the same folder', async () => {
        vi.mocked(backend.ExportPhotos).mockResolvedValueOnce(
            result({ exported: ['/in/a.jpg'], failures: [{ path: '/in/b.jpg', reason: 'disk full' }] }));
        const user = await openSheet();
        await ready();
        await user.click(confirm());
        await user.click(await screen.findByRole('button', { name: 'Try these again' }));

        const [, again] = vi.mocked(backend.ExportPhotos).mock.calls;
        expect(again[0]).toEqual([photo('b.jpg')]);
        expect(again.slice(1)).toEqual(vi.mocked(backend.ExportPhotos).mock.calls[0].slice(1));
    });
});

describe('alongText', () => {
    it.each([
        [{}, undefined],
        [{ sidecars: count(1) }, 'With 1 .xmp file.'],
        [{ sidecars: count(3), liveVideos: count(1) }, 'With 3 .xmp files and 1 Live Photo video.'],
        [{ sidecars: count(1), liveVideos: count(2), raws: count(3) }, 'With 1 .xmp file, 2 Live Photo videos and 3 RAW files.'],
    ])('names what came along: %j', (contents, text) => {
        expect(alongText(ExportContents.createFrom(contents))).toBe(text);
    });
});
