import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { emit, reset } from '../hooks/fakeRuntime';
import { SystemStatus } from './SystemStatus';

vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('shows the figures that the backend sends', () => {
    render(<SystemStatus vlmStatus={null} onVLMClick={vi.fn()} />);
    act(() => emit('sys-metrics', { cpu: 12.5, ram: 300, diskRead: 0, diskWrite: 0, netSent: 0, netRecv: 0 }));

    expect(screen.getByTitle('CPU Usage').textContent).toBe('CPU: 12.5%');
});
