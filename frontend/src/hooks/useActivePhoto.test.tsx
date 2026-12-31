import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { model } from '../../wailsjs/go/models';
import { useActivePhoto, type Direction } from './useActivePhoto';

const photos = ['a', 'b', 'c'].map(Path => model.Photo.createFrom({ Path }));

afterEach(cleanup);

it.each<[Direction, string]>([
    ['ArrowRight', 'a'],
    ['ArrowDown', 'b'],
    ['ArrowLeft', ''],
    ['ArrowUp', ''],
])('goes from no photo to the right place with %s', (direction, expected) => {
    const { result } = renderHook(() => useActivePhoto());
    act(() => result.current.step(photos, direction, 2));

    expect(result.current.path).toBe(expected);
});

it('shows the photo at once', () => {
    const { result } = renderHook(() => useActivePhoto());
    act(() => result.current.show(photos[0]));
    act(() => result.current.step(photos, 'ArrowRight', 2));

    expect(result.current.path).toBe('b');
    expect(result.current.photo?.Path).toBe('b');
});
