import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from './fakeRuntime';
import { useAIResults } from './useAIResults';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('keeps a score that arrives while the saved ones load', async () => {
    let finish: (results: unknown) => void = () => {};
    vi.mocked(backend.GetAIResults).mockReturnValue(new Promise(resolve => { finish = resolve; }) as never);
    const keepPeople = vi.fn();
    const { result } = renderHook(() => useAIResults('/p', '', keepPeople));
    act(() => emit('ai:photo-scored', { path: '/p/a.jpg', score: 0.9 }));
    await act(async () => finish({ scores: [{ photoPath: '/p/a.jpg', overallScore: 0.1, faceCount: 0 }], clusters: [{ id: 4 }] }));

    await waitFor(() => expect(result.current.people).toHaveLength(1));
    expect(result.current.scores['/p/a.jpg'].score).toBe(0.9);
    expect(keepPeople).toHaveBeenLastCalledWith([4]);
});
