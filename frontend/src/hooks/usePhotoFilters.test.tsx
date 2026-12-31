import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { usePhotoFilters } from './usePhotoFilters';

afterEach(cleanup);

it('drops only the chosen people who are gone', () => {
    const { result } = renderHook(() => usePhotoFilters());
    act(() => { result.current.setPeople([1, 2]); result.current.setMinQuality(30); });
    act(() => result.current.keepPeople([2, 3]));

    expect(result.current.filters.people).toEqual([2]);
    expect(result.current.filters.minQuality).toBe(30);
});
