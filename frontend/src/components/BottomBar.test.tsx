import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { emit, reset } from '../hooks/fakeRuntime';
import { BottomBar } from './BottomBar';

vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        disconnect() {}
    });
});
afterEach(() => {
    cleanup();
    reset();
    vi.unstubAllGlobals();
});

it('shows the figures that the backend sends', () => {
    render(<BottomBar photoCount={0} selectedCount={0} loading={false} />);
    act(() => emit('sys-metrics', { cpu: 12.5, ram: 300, diskRead: 0, diskWrite: 0, netSent: 0, netRecv: 0 }));

    expect(screen.getByTitle('CPU Usage').textContent).toBe('CPU: 12.5%');
});
