import { useState } from 'react';
import { ExportPhotos, SelectExportDirectory } from '../../wailsjs/go/app/App';
import type { model } from '../../wailsjs/go/models';

/** What went wrong with an export. */
export interface ExportProblem {
    exportedCount: number;
    failures: model.ExportFailure[];
    fatalError?: string;
}

/** Copying the picked photos to a new folder: first where to, then under which name. */
export function useExport(picked: () => model.Photo[], onComplete: (paths: string[]) => void) {
    const [lastTarget, setLastTarget] = useState('');
    // Kept after its dialog is closed, so that Activity can show it again.
    const [lastProblem, setLastProblem] = useState<ExportProblem | null>(null);
    const [exporting, setExporting] = useState(false);
    const [target, setTarget] = useState<{ destDir: string; folderName: string } | null>(null);
    const [problem, setProblem] = useState<ExportProblem | null>(null);

    const start = async () => {
        if (picked().length === 0) return;
        try {
            const destDir = await SelectExportDirectory();
            if (!destDir) return;
            const now = new Date();
            // toISOString() is UTC, so shift it to get the local date and time.
            const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
            const folderName = `Session_${local.toISOString().replace(/[-:T]/g, '').slice(0, 14)}`;
            setTarget({ destDir, folderName });
        } catch (e) {
            console.error('[export] failed to choose a folder:', e);
        }
    };

    const confirm = async () => {
        if (!target) return;
        const { destDir, folderName } = target;
        setTarget(null);
        setExporting(true);
        setLastTarget('');
        setLastProblem(null);
        const report = (found: ExportProblem) => {
            setLastProblem(found);
            setProblem(found);
        };
        try {
            const { exported, failures } = await ExportPhotos(picked(), destDir, folderName);
            onComplete(exported);
            if (exported.length > 0) setLastTarget(`${destDir}${destDir.includes('\\') ? '\\' : '/'}${folderName}`);
            if (failures.length > 0) report({ exportedCount: exported.length, failures });
        } catch (e) {
            console.error('[export] failed:', e);
            report({ exportedCount: 0, failures: [], fatalError: String(e) });
        } finally {
            setExporting(false);
        }
    };

    return {
        exporting,
        /** The folder that the last export filled, or ''. */
        lastTarget,
        /** What went wrong with the last export, or null. */
        lastProblem,
        showProblem: () => setProblem(lastProblem),
        target,
        problem,
        start,
        confirm,
        rename: (folderName: string) => setTarget(t => t ? { ...t, folderName } : t),
        cancel: () => setTarget(null),
        dismissProblem: () => setProblem(null),
    };
}
