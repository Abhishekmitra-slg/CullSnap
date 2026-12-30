import { useCallback, useMemo, useState } from 'react';
import type { PhotoFilters } from '../photoFilters';

/** The chosen filters and how to change them. */
export interface PhotoFilterState {
    filters: PhotoFilters;
    setSortByScore: (enabled: boolean) => void;
    setMinQuality: (threshold: number) => void;
    setHasFaces: (enabled: boolean) => void;
    setPeople: (ids: number[]) => void;
    /** Drops the chosen people who are not among the given ones. */
    keepPeople: (ids: number[]) => void;
}

/** Holds the filters of the grid. All but the people stay when another folder is opened. */
export function usePhotoFilters(): PhotoFilterState {
    const [sortByScore, setSortByScore] = useState(false);
    const [minQuality, setMinQuality] = useState(0);
    const [hasFaces, setHasFaces] = useState(false);
    const [people, setPeople] = useState<number[]>([]);

    const keepPeople = useCallback((ids: number[]) => {
        setPeople(prev => prev.filter(id => ids.includes(id)));
    }, []);
    const filters = useMemo(() => ({ sortByScore, minQuality, hasFaces, people }),
        [sortByScore, minQuality, hasFaces, people]);

    return { filters, setSortByScore, setMinQuality, setHasFaces, setPeople, keepPeople };
}
