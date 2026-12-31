import { useCallback, useState } from 'react';
import { GetPhotoInfo, ReadPhotoInfo } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';
import type { FolderLoad } from './useFolder';

/** When the photos of a folder were taken. */
export interface PhotoDates {
    /** The folder the capture times are of. */
    dir: string;
    /** Capture times by path, null while they are being read. */
    takenAt: ReadonlyMap<string, string> | null;
    reading: boolean;
    /** Takes the times that are stored. Resolves to whether some are still to be read. */
    stored: (load: FolderLoad) => Promise<boolean>;
    /** Reads the rest, which is for after the thumbnails. */
    read: (load: FolderLoad) => Promise<void>;
}

async function timesOf(dir: string): Promise<Map<string, string>> {
    try {
        return new Map((await GetPhotoInfo(dir) ?? []).map(info => [info.path, info.takenAt]));
    } catch (e) {
        reportError('capture times', e);
        return new Map();
    }
}

/**
 * Holds the capture times of the open folder. They are given out all at once, so
 * that the order changes once and not under the pointer as they come in.
 */
export function usePhotoDates(): PhotoDates {
    const [state, setState] = useState<{ dir: string; takenAt: ReadonlyMap<string, string> | null; reading: boolean }>(
        { dir: '', takenAt: null, reading: false });

    const stored = useCallback(async (load: FolderLoad) => {
        setState({ dir: load.dir, takenAt: null, reading: false });
        const times = await timesOf(load.dir);
        if (load.isStale()) return false;
        // Videos have no capture time of their own, so they are not waited for.
        const missing = load.photos().some(p => !p.IsVideo && !times.has(p.Path));
        setState({ dir: load.dir, takenAt: missing ? null : times, reading: missing });
        return missing;
    }, []);

    const read = useCallback(async (load: FolderLoad) => {
        try {
            await ReadPhotoInfo(load.dir);
        } catch (e) {
            reportError('reading capture times', e);
        }
        const times = await timesOf(load.dir);
        if (load.isStale()) return;
        setState({ dir: load.dir, takenAt: times, reading: false });
    }, []);

    return { ...state, stored, read };
}
