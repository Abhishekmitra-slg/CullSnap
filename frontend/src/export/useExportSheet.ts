import { useEffect, useRef, useState } from 'react';
import {
    EstimateExport, ExportPhotos, GetAppConfig, GetExportPlace, SelectExportDirectory, SetSetting,
} from '../../wailsjs/go/app/App';
import {ExportOptions, type ExportContents, type ExportFailure, type ExportPlace, type ExportResult, type Photo} from '../backend';

export interface ExportProblem {
    exportedCount: number;
    failures: ExportFailure[];
    fatalError?: string;
}

export type ExportWhat = 'picked' | 'selected' | 'shown';

/** The photos the sheet can offer, as they were when it was opened. */
export type ExportChoices = Record<ExportWhat, Photo[]>;

/** The switches that decide which files come along. */
export type FileSwitch = 'sidecars' | 'liveVideo' | 'raw';

export type Switch = FileSwitch | 'datePrefix';

const FILE_SWITCHES: FileSwitch[] = ['sidecars', 'liveVideo', 'raw'];

const SETTINGS: Record<Switch, string> = {
    sidecars: 'exportSidecars', liveVideo: 'exportLiveVideo', raw: 'exportRAW', datePrefix: 'exportDatePrefix',
};

/** What the export would write: in total, and for each kind if its switch were on. */
export interface Estimate {
    total: ExportContents;
    kinds: Record<FileSwitch, number>;
}

interface Sheet {
    /** Which opening of the sheet this is. */
    id: number;
    choices: ExportChoices;
    what: ExportWhat | '';
    folderName: string;
    destDir: string;
    options: ExportOptions;
    /** The assistant that chose the selected photos, if one asked for this. */
    chosenBy?: string;
}

export function sum(contents: ExportContents): { files: number; bytes: number } {
    const counts = [contents.picked, contents.sidecars, contents.liveVideos, contents.raws];
    return counts.reduce((total, c) => ({ files: total.files + c.files, bytes: total.bytes + c.bytes }), { files: 0, bytes: 0 });
}

function sessionName(): string {
    const now = new Date();
    // toISOString() is UTC, so shift it to get the local date and time.
    const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
    return `Session_${local.toISOString().replace(/[-:T]/g, '').slice(0, 14)}`;
}

const kindOf = (contents: ExportContents, which: FileSwitch): number =>
    ({ sidecars: contents.sidecars, liveVideo: contents.liveVideos, raw: contents.raws })[which].files;

// The estimate for the chosen photos and switches. An answer that a newer question
// has overtaken is dropped.
function useEstimate(photos: Photo[] | undefined, options: ExportOptions | undefined): { estimate: Estimate | null; failed: boolean } {
    const [found, setFound] = useState<{ photos: Photo[]; key: string; estimate: Estimate | null } | null>(null);
    const key = options ? `${options.sidecars} ${options.liveVideo} ${options.raw}` : '';
    useEffect(() => {
        if (!photos || photos.length === 0 || !options) return;
        let overtaken = false;
        const paths = photos.map(p => p.Path);
        const ask = (chosen: ExportOptions) => EstimateExport(paths, chosen);
        const estimate = async (): Promise<Estimate> => {
            const total = await ask(options);
            const kinds = {} as Record<FileSwitch, number>;
            for (const which of FILE_SWITCHES) {
                const contents = options[which] ? total : await ask(ExportOptions.createFrom({ ...options, [which]: true }));
                kinds[which] = kindOf(contents, which);
            }
            return { total, kinds };
        };
        estimate()
            .then(next => { if (!overtaken) setFound({ photos, key, estimate: next }); })
            .catch(e => {
                console.error('[export] failed to estimate:', e);
                if (!overtaken) setFound({ photos, key, estimate: null });
            });
        return () => { overtaken = true; };
        // key stands for the three switches in options.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [photos, key]);
    const current = found && found.photos === photos && found.key === key ? found : null;
    return { estimate: current?.estimate ?? null, failed: !!current && !current.estimate };
}

// Where the files would go. Asked again when the folder or its name changes. An
// answer counts only for the sheet and the destination it was asked for.
function usePlace(sheet: Sheet | null): ExportPlace | null {
    const [found, setFound] = useState<{ id: number; destDir: string; place: ExportPlace | null } | null>(null);
    const id = sheet?.id;
    const destDir = sheet?.destDir;
    const folderName = sheet?.folderName ?? '';
    useEffect(() => {
        if (id === undefined || destDir === undefined) return;
        let overtaken = false;
        GetExportPlace(destDir, folderName)
            .then(place => { if (!overtaken) setFound({ id, destDir, place: place ?? null }); })
            .catch(e => console.error('[export] failed to look at the destination:', e));
        return () => { overtaken = true; };
    }, [id, destDir, folderName]);
    return found && found.id === id && found.destDir === destDir ? found.place : null;
}

export function useExportSheet(onComplete: (result: ExportResult) => void) {
    const [sheet, setSheet] = useState<Sheet | null>(null);
    const [lastTarget, setLastTarget] = useState('');
    // Kept after its dialog is closed, so that Activity can show it again.
    const [lastProblem, setLastProblem] = useState<ExportProblem | null>(null);
    const [problem, setProblem] = useState<ExportProblem | null>(null);
    const [exporting, setExporting] = useState(false);
    // What "Try these again" repeats.
    const last = useRef<{
        photos: Photo[]; destDir: string; folderName: string; options: ExportOptions;
    } | null>(null);
    const opening = useRef(0);

    const what = sheet?.what || undefined;
    const photos = what ? sheet?.choices[what] : undefined;
    const { estimate, failed: countFailed } = useEstimate(photos, sheet?.options);
    const place = usePlace(sheet);
    const destination = sheet?.destDir || place?.destination || '';

    // what is the choice that the sheet starts with, if the caller knows it.
    const open = async (choices: ExportChoices, what?: ExportWhat, chosenBy?: string) => {
        const mine = ++opening.current;
        let options = ExportOptions.createFrom({ sidecars: true, liveVideo: true, raw: false, datePrefix: false });
        try {
            const config = await GetAppConfig();
            options = ExportOptions.createFrom({
                sidecars: config.exportSidecars, liveVideo: config.exportLiveVideo, raw: config.exportRAW,
                datePrefix: config.exportDatePrefix,
            });
        } catch (e) {
            console.error('[export] failed to read the settings:', e);
        }
        if (mine !== opening.current) return;
        // Without picks the person says what to export; the sheet does not guess.
        setSheet({ id: mine, choices, what: what ?? (choices.picked.length > 0 ? 'picked' : ''), folderName: sessionName(), destDir: '', options, chosenBy });
    };

    const update = (change: Partial<Sheet>) => setSheet(s => s && { ...s, ...change });

    const chooseDestination = async () => {
        try {
            const dir = await SelectExportDirectory();
            if (dir) update({ destDir: dir });
        } catch (e) {
            console.error('[export] failed to choose a folder:', e);
        }
    };

    const setSwitch = (which: Switch, on: boolean) => {
        if (!sheet) return;
        update({ options: ExportOptions.createFrom({ ...sheet.options, [which]: on }) });
        SetSetting(SETTINGS[which], String(on)).catch(e => console.error('[export] failed to save the choice:', e));
    };

    const run = async (chosen: Photo[], destDir: string, folderName: string, options: ExportOptions) => {
        last.current = { photos: chosen, destDir, folderName, options };
        setExporting(true);
        setLastTarget('');
        setLastProblem(null);
        setProblem(null);
        const report = (found: ExportProblem) => {
            setLastProblem(found);
            setProblem(found);
        };
        try {
            const result = await ExportPhotos(chosen, destDir, folderName, options);
            onComplete(result);
            const separator = destDir.includes('\\') ? '\\' : '/';
            if (result.exported.length > 0) setLastTarget(folderName ? `${destDir}${separator}${folderName}` : destDir);
            if (result.failures.length > 0) report({ exportedCount: result.exported.length, failures: result.failures });
        } catch (e) {
            console.error('[export] failed:', e);
            report({ exportedCount: 0, failures: [], fatalError: String(e) });
        } finally {
            setExporting(false);
        }
    };

    const ready = !!sheet && !!photos?.length && !!destination && !place?.missing && sheet.folderName.trim() !== '' && !exporting;
    const confirm = () => {
        if (!sheet || !photos || !ready) return;
        setSheet(null);
        void run(photos, destination, sheet.folderName, sheet.options);
    };
    const retry = () => {
        if (!last.current || !problem) return;
        const failed = new Set(problem.failures.map(f => f.path));
        const { photos: before, destDir, folderName, options } = last.current;
        void run(before.filter(p => failed.has(p.Path)), destDir, folderName, options);
    };

    return {
        exporting,
        sheet: sheet && { ...sheet, destination, estimate, countFailed, place, ready },
        open,
        close: () => { opening.current++; setSheet(null); },
        choose: (next: ExportWhat) => update({ what: next }),
        rename: (folderName: string) => update({ folderName }),
        chooseDestination,
        setSwitch,
        confirm,
        retry,
        /** The folder that the last export filled, or ''. */
        lastTarget,
        /** What went wrong with the last export, or null. */
        lastProblem,
        problem,
        showProblem: () => setProblem(lastProblem),
        dismissProblem: () => setProblem(null),
    };
}

export type ExportSheetState = NonNullable<ReturnType<typeof useExportSheet>['sheet']>;
