import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { GetAIResults, GetPhotoAIScore } from '../../wailsjs/go/app/App';
import type { storage } from '../../wailsjs/go/models';
import type { Scores } from '../filters/filtering';
import { useBackendEvent } from './useBackendEvent';

/** What the analysis of the open folder found. */
export interface AIResults {
    scores: Scores;
    /** The folder whose saved results have been loaded, or ''. */
    loadedDir: string;
    /** Scored photos that the next analysis would describe. */
    undescribed: ReadonlySet<string>;
    people: storage.FaceCluster[];
    hiddenPeople: storage.FaceCluster[];
    /** The faces of the highlighted photo. */
    faces: (Omit<storage.FaceDetection, 'clusterId' | 'convertValues'> & { clusterId?: number })[];
    /** Loads the results again, after people or score weights have changed. */
    reload: () => void;
    clear: () => void;
}

/**
 * Holds the results of the analysis. keepPeople is told who still exists, so
 * that the grid is not filtered by someone who is gone; it must not change.
 */
export function useAIResults(dir: string, activePath: string, keepPeople: (ids: number[]) => void): AIResults {
    const [scores, setScores] = useState<Scores>({});
    const [undescribed, setUndescribed] = useState<ReadonlySet<string>>(new Set<string>());
    const [people, setPeople] = useState<storage.FaceCluster[]>([]);
    const [hiddenPeople, setHiddenPeople] = useState<storage.FaceCluster[]>([]);
    const [detections, setDetections] = useState<storage.FaceDetection[]>([]);
    const [version, setVersion] = useState(0);
    const [loadedDir, setLoadedDir] = useState('');
    // Photos whose score arrived since the saved results were last requested.
    const liveScores = useRef(new Set<string>());

    const reload = useCallback(() => setVersion(n => n + 1), []);
    const clear = useCallback(() => {
        setScores({});
        setUndescribed(new Set<string>());
        setPeople([]);
        setHiddenPeople([]);
    }, []);

    useBackendEvent('ai:photo-scored', (data: any) => {
        console.log('[ai] photo-scored:', data?.path);
        if (data?.path && data?.score != null) {
            liveScores.current.add(data.path);
            setScores(prev => ({
                ...prev,
                [data.path]: { score: data.score, faceCount: data.faceCount ?? 0 },
            }));
        }
    });
    // The event only has the number of clusters.
    useBackendEvent('ai:complete', reload);

    useEffect(() => {
        clear();
        setLoadedDir('');
        keepPeople([]);
    }, [dir, clear, keepPeople]);

    // Analysis only sends events for newly scored photos, so earlier results have
    // to be loaded, or badges, sorting and re-analyzing are missing after a restart.
    useEffect(() => {
        if (!dir) return;
        let stale = false;
        liveScores.current.clear();
        GetAIResults(dir).then(results => {
            if (stale) return;
            const saved = Object.fromEntries((results?.scores ?? []).map(s =>
                [s.photoPath, { score: s.overallScore, faceCount: s.faceCount }]));
            // Saved scores follow the current weights, unlike those shown before.
            // Only scores that arrived while loading are newer.
            const live = new Set(liveScores.current);
            setScores(prev => ({
                ...saved,
                ...Object.fromEntries(Object.entries(prev).filter(([path]) => live.has(path) || !(path in saved))),
            }));
            setUndescribed(new Set(results?.undescribed ?? []));
            const found = results?.clusters ?? [];
            setPeople(found);
            setHiddenPeople(results?.hiddenClusters ?? []);
            // Merged, hidden and regrouped people are gone. Filtering by them would
            // leave an empty grid.
            keepPeople(found.map(c => c.id));
            setLoadedDir(dir);
        }).catch(err => console.error('[ai] failed to load saved results:', err));
        return () => { stale = true; };
    }, [dir, version, keepPeople]);

    // Load face detections when the active photo or the people change
    useEffect(() => {
        if (!activePath) {
            setDetections([]);
            return;
        }
        let stale = false;
        GetPhotoAIScore(activePath).then(result => {
            if (!stale) setDetections(result?.detections || []);
        }).catch(err => {
            console.warn('[ai] failed to load faces:', err);
            if (!stale) setDetections([]);
        });
        return () => { stale = true; };
    }, [activePath, version]);

    // A person who is hidden or gone can't be chosen.
    const faces = useMemo(() => detections.map(face => ({
        ...face,
        clusterId: people.some(c => c.id === face.clusterId) ? face.clusterId : undefined,
    })), [detections, people]);

    return { scores, loadedDir, undescribed, people, hiddenPeople, faces, reload, clear };
}
