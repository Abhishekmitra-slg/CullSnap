import { useCallback, useRef, useState } from 'react';
import { NO_FILTERS, type Filters } from '../filters/filtering';

/** The chosen filters and how to change them. */
export interface PhotoFilterState {
    filters: Filters;
    set: (change: Partial<Filters>) => void;
    setPeople: (ids: number[]) => void;
    /** Drops the chosen people who are not among the given ones. */
    keepPeople: (ids: number[]) => void;
    clear: () => void;
}

/** Holds the filters of the folder that is shown. Another folder starts with none. */
export function usePhotoFilters(dir: string): PhotoFilterState {
    const [chosen, setChosen] = useState<{ dir: string; filters: Filters }>({ dir, filters: NO_FILTERS });
    const filters = chosen.dir === dir ? chosen.filters : NO_FILTERS;
    // So that the functions stay the same ones: results that arrive later call them.
    const dirRef = useRef(dir);
    dirRef.current = dir;

    const change = useCallback((next: (current: Filters) => Filters) => {
        setChosen(last => {
            const current = last.dir === dirRef.current ? last.filters : NO_FILTERS;
            const filters = next(current);
            return filters === current && last.dir === dirRef.current ? last : { dir: dirRef.current, filters };
        });
    }, []);
    const set = useCallback((part: Partial<Filters>) => change(f => ({ ...f, ...part })), [change]);
    const setPeople = useCallback((people: number[]) => set({ people }), [set]);
    const keepPeople = useCallback((ids: number[]) => change(f => {
        const people = f.people.filter(id => ids.includes(id));
        return people.length === f.people.length ? f : { ...f, people };
    }), [change]);
    const clear = useCallback(() => change(() => NO_FILTERS), [change]);

    return { filters, set, setPeople, keepPeople, clear };
}
