import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { useTheme } from './useTheme';

afterEach(cleanup);

it('sets the theme on the whole page', () => {
    const { result } = renderHook(() => useTheme());
    expect(document.documentElement.dataset.theme).toBe('dark');
    act(() => result.current[1]('light'));

    expect(document.documentElement.dataset.theme).toBe('light');
});
