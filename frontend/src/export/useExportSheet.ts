import { useEffect, useRef, useState } from 'react';
import {
    EstimateExport, ExportPhotos, GetAppConfig, GetExportPlace, SelectExportDirectory, SetSetting,
} from '../../wailsjs/go/app/App';
import { app, model } from '../../wailsjs/go/models';

/** What went wrong with an export. */
export interface ExportProblem {
    exportedCount: number;
    failures: model.ExportFailure[];
    fatalError?: string;
}

/** Which photos the export takes. */
export type ExportWhat = 'picked' | 'selected' | 'shown';

/** The photos the sheet can offer, as they were when it was opened. */
export type ExportChoices = Record<ExportWhat, model.Photo[]>;

export type Switch = 'sidecars' | 'liveVideo' | 'raw';

const SETTINGS: Record<Switch, string> = { sidecars: 'exportSidecars', liveVideo: 'exportLiveVideo', raw: 'exportRAW' };

/** What the export would write: in total, and for each kind if its switch were on. */
export interface Estimate {
    total: model.ExportContents;
    kinds: Record<Switch, number>;
}

interface Sheet {
    /** Which opening of the sheet this is. */
    id: number;
    choices: ExportChoices;
    what: ExportWhat | '';
    folderName: string;
    destDir: string;
    options: model.ExportOptions;
}

export function sum(contents: model.ExportContents): { files: number; bytes: number } {
    const counts = [contents.picked, contents.sidecars, contents.liveVideos, contents.raws];
    return counts.reduce((total, c) => ({ files: total.files + c.files, bytes: total.bytes + c.bytes }), { files: 0, bytes: 0 });
}

function sessionName(): string {
    const now = new Date();
    // toISOString() is UTC, so shift it to get the local date and time.
    const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
    return `Session_${local.toISOString().replace(/[-:T]/g, '').slice(0, 14)}`;
}

const kindOf = (contents: model.ExportContents, which: Switch): number =>
    ({ sidecars: contents.sidecars, liveVideo: contents.liveVideos, raw: contents.raws })[which].files;

// The estimate for the chosen photos and switches. An answer that a newer question
// has overtaken is dropped.
function useEstimate(photos: model.Photo[] | undefined, options: model.ExportOptions | undefined): { estimate: Estimate | null; failed: boolean } {
    const [found, setFound] = useState<{ photos: model.Photo[]; key: string; estimate: Estimate | null } | null>(null);
    const key = options ? `${options.sidecars} ${options.liveVideo} ${options.raw}` : '';
    useEffect(() => {
        if (!photos || photos.length === 0 || !options) return;
        let overtaken = false;
        const paths = photos.map(p => p.Path);
        const ask = (chosen: model.ExportOptions) => EstimateExport(paths, chosen);
        const estimate = async (): Promise<Estimate> => {
            const total = await ask(options);
            const kinds = {} as Record<Switch, number>;
            for (const which of Object.keys(SETTINGS) as Switch[]) {
                const contents = options[which] ? total : await ask(model.ExportOptions.createFrom({ ...options, [which]: true }));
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
function usePlace(sheet: Sheet | null): app.ExportPlace | null {
    const [found, setFound] = useState<{ id: number; destDir: string; place: app.ExportPlace | null } | null>(null);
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

/** The export sheet and the export it starts. */
export function useExportSheet(onComplete: (result: model.ExportResult) => void) {
    const [sheet, setSheet] = useState<Sheet | null>(null);
    const [lastTarget, setLastTarget] = useState('');
    // Kept after its dialog is closed, so that Activity can show it again.
    const [lastProblem, setLastProblem] = useState<ExportProblem | null>(null);
    const [problem, setProblem] = useState<ExportProblem | null>(null);
    const [exporting, setExporting] = useState(false);
    // What "Try these again" repeats.
    const last = useRef<{
        photos: model.Photo[]; destDir: string; folderName: string; options: model.ExportOptions;
    } | null>(null);
    const opening = useRef(0);
    // The RAW file that each shown photo of a pair stands for too.
    const pickedWith = useRef<Record<string, string>>({});

    const what = sheet?.what || undefined;
    const photos = what ? sheet?.choices[what] : undefined;
    const { estimate, failed: countFailed } = useEstimate(photos, sheet?.options);
    const place = usePlace(sheet);
    const destination = sheet?.destDir || place?.destination || '';

    const open = async (choices: ExportChoices, raws: ReadonlyMap<string, string> = new Map()) => {
        pickedWith.current = Object.fromEntries(raws);
        const mine = ++opening.current;
        let options = model.ExportOptions.createFrom({ sidecars: true, liveVideo: true, raw: false });
        try {
            const config = await GetAppConfig();
            options = model.ExportOptions.createFrom({
                sidecars: config.exportSidecars, liveVideo: config.exportLiveVideo, raw: config.exportRAW,
            });
        } catch (e) {
            console.error('[export] failed to read the settings:', e);
        }
        if (mine !== opening.current) return;
        // Without picks the person says what to export; the sheet does not guess.
        setSheet({ id: mine, choices, what: choices.picked.length > 0 ? 'picked' : '', folderName: sessionName(), destDir: '', options });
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
        update({ options: model.ExportOptions.createFrom({ ...sheet.options, [which]: on }) });
        SetSetting(SETTINGS[which], String(on)).catch(e => console.error('[export] failed to save the choice:', e));
    };

    const run = async (chosen: model.Photo[], destDir: string, folderName: string, options: model.ExportOptions) => {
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
        void run(photos, destination, sheet.folderName,
            model.ExportOptions.createFrom({ ...sheet.options, pickedWith: pickedWith.current }));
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
