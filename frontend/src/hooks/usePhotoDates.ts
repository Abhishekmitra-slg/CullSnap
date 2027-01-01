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
    /** Upright sizes by path, of the photos that have been read. */
    sizes: ReadonlyMap<string, { width: number; height: number }>;
    /** Takes the times that are stored. Resolves to whether some are still to be read. */
    stored: (load: FolderLoad) => Promise<boolean>;
    /** Reads the rest, which is for after the thumbnails. */
    read: (load: FolderLoad) => Promise<void>;
}

interface Read {
    times: Map<string, string>;
    sizes: Map<string, { width: number; height: number }>;
}

async function read(dir: string): Promise<Read> {
    try {
        const infos = await GetPhotoInfo(dir) ?? [];
        return {
            times: new Map(infos.map(info => [info.path, info.takenAt])),
            sizes: new Map(infos.filter(i => i.width > 0 && i.height > 0).map(i => [i.path, { width: i.width, height: i.height }])),
        };
    } catch (e) {
        reportError('capture times', e);
        return { times: new Map(), sizes: new Map() };
    }
}

interface State {
    dir: string;
    takenAt: ReadonlyMap<string, string> | null;
    reading: boolean;
    sizes: ReadonlyMap<string, { width: number; height: number }>;
}

const NONE: ReadonlyMap<string, { width: number; height: number }> = new Map();

/**
 * Holds the capture times of the open folder. They are given out all at once, so
 * that the order changes once and not under the pointer as they come in.
 */
export function usePhotoDates(): PhotoDates {
    const [state, setState] = useState<State>({ dir: '', takenAt: null, reading: false, sizes: NONE });

    const stored = useCallback(async (load: FolderLoad) => {
        // Those of the same folder hold until the new ones are there, so that
        // reading it again does not change the order twice.
        setState(before => before.dir === load.dir ? { ...before, reading: false }
            : { dir: load.dir, takenAt: null, reading: false, sizes: NONE });
        const { times, sizes } = await read(load.dir);
        if (load.isStale()) return false;
        // Videos have no capture time of their own, so they are not waited for.
        const missing = load.photos().some(p => !p.IsVideo && !times.has(p.Path));
        setState(before => ({ dir: load.dir, takenAt: missing ? before.takenAt : times, reading: missing, sizes }));
        return missing;
    }, []);

    const readRest = useCallback(async (load: FolderLoad) => {
        try {
            await ReadPhotoInfo(load.dir);
        } catch (e) {
            reportError('reading capture times', e);
        }
        const { times, sizes } = await read(load.dir);
        if (load.isStale()) return;
        setState({ dir: load.dir, takenAt: times, reading: false, sizes });
    }, []);

    return { ...state, stored, read: readRest };
}
