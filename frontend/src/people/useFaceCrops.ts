import { useEffect, useState } from 'react';
import { GetFaceCrops } from '../../wailsjs/go/app/App';
import type { app } from '../../wailsjs/go/models';
import { reportError } from '../errorLog';
import { REST_MS } from '../loupe/usePictures';

export interface FaceCropsState {
    /** Null until the faces of this very photo are here. */
    faces: app.PhotoFace[] | null;
    failed: boolean;
}

/**
 * The faces of the photo the inspector shows, at its real pixels. path is '' while
 * nothing is to be loaded. revision changes when the faces may have changed.
 */
export function useFaceCrops(path: string, revision: string): FaceCropsState {
    const [answer, setAnswer] = useState<{ path: string; faces: app.PhotoFace[] | null } | null>(null);

    useEffect(() => {
        if (!path) return;
        let cancelled = false;
        const load = async () => {
            try {
                const faces = await GetFaceCrops(path);
                if (!cancelled) setAnswer({ path, faces: faces ?? [] });
            } catch (e) {
                reportError('faces of a photo', e);
                if (!cancelled) setAnswer({ path, faces: null });
            }
        };
        // Cutting faces decodes the whole photo, so not for those a held arrow key passes.
        const rest = setTimeout(() => void load(), REST_MS);
        return () => {
            cancelled = true;
            clearTimeout(rest);
        };
    }, [path, revision]);

    const current = path && answer?.path === path ? answer : null;
    return { faces: current?.faces ?? null, failed: current !== null && current.faces === null };
}
