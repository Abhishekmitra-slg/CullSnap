import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { WatchMetrics } from '../../wailsjs/go/app/App';
import { emit, reset } from '../hooks/fakeRuntime';
import { Diagnostics } from './Diagnostics';

vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));
vi.mock('../../wailsjs/go/app/App', () => ({ WatchMetrics: vi.fn(() => Promise.resolve()) }));

afterEach(() => {
    cleanup();
    reset();
    vi.useRealTimers();
});

it('asks for the figures only while it is on screen', () => {
    vi.useFakeTimers();
    const { unmount } = render(<Diagnostics />);
    expect(WatchMetrics).toHaveBeenLastCalledWith(true);

    act(() => emit('sys-metrics', { cpu: 12.5, ram: 300, diskRead: 0, diskWrite: 0, netSent: 0, netRecv: 0 }));
    expect(screen.getByText('12.5 %')).toBeTruthy();

    act(() => { vi.advanceTimersByTime(9000); });
    expect(vi.mocked(WatchMetrics).mock.calls).toEqual([[true], [true], [true]]);

    unmount();
    expect(WatchMetrics).toHaveBeenLastCalledWith(false);
    act(() => { vi.advanceTimersByTime(60_000); });
    expect(WatchMetrics).toHaveBeenCalledTimes(4);
});
