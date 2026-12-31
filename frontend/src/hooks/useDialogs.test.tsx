import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { useDialogs } from './useDialogs';

afterEach(cleanup);

it('opens and closes dialogs one by one', () => {
    const { result } = renderHook(() => useDialogs());
    act(() => { result.current.show('settings'); result.current.show('aiOnboarding'); });
    act(() => result.current.close('aiOnboarding'));

    expect(result.current.isOpen('settings')).toBe(true);
    expect(result.current.isOpen('aiOnboarding')).toBe(false);
});
