import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from './fakeRuntime';
import { useStartup } from './useStartup';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('loads again once the backend is ready, and tells about news once', async () => {
    vi.mocked(backend.GetAppConfig).mockResolvedValueOnce(undefined as never)
        .mockResolvedValue({ probe: { OS: 'linux' } } as never);
    vi.mocked(backend.ShouldShowWhatsNew).mockResolvedValue(true);
    const showWhatsNew = vi.fn();
    const { result } = renderHook(() => useStartup(showWhatsNew));
    await act(async () => {});
    expect(result.current.probe).toBeUndefined();
    act(() => emit('app-ready'));

    await waitFor(() => expect(result.current.probe).toEqual({ OS: 'linux' }));
    expect(showWhatsNew).toHaveBeenCalledOnce();
});
