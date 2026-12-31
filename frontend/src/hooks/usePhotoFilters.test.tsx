import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { NO_FILTERS } from '../filters/filtering';
import { usePhotoFilters } from './usePhotoFilters';

afterEach(cleanup);

it('drops only the chosen people who are gone', () => {
    const { result } = renderHook(() => usePhotoFilters('/a'));
    act(() => { result.current.setPeople([1, 2]); result.current.set({ minScore: 30 }); });
    act(() => result.current.keepPeople([2, 3]));

    expect(result.current.filters.people).toEqual([2]);
    expect(result.current.filters.minScore).toBe(30);
});

it('starts another folder with no filters, and keeps the object while nothing changes', () => {
    const { result, rerender } = renderHook((dir: string) => usePhotoFilters(dir), { initialProps: '/a' });
    act(() => result.current.set({ flag: 'picked' }));
    const chosen = result.current.filters;
    act(() => result.current.keepPeople([]));
    expect(result.current.filters).toBe(chosen);

    rerender('/b');
    expect(result.current.filters).toBe(NO_FILTERS);
    act(() => result.current.set({ exported: true }));
    expect(result.current.filters.flag).toBe('any');
    act(() => result.current.clear());
    expect(result.current.filters).toEqual(NO_FILTERS);
});
