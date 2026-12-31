import { act, cleanup, render, screen, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { emit, reset } from '../hooks/fakeRuntime';
import { ToastRegion } from '../ui/Toast/ToastRegion';
import { DeviceToast } from './DeviceToast';

vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('offers to import from the connected device until it is unplugged', async () => {
    const onImport = vi.fn();
    render(<><DeviceToast onImport={onImport} /><ToastRegion /></>);
    act(() => emit('device-connected', { name: 'Test Phone', serial: '1' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }));
    expect(onImport).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByText('Test Phone connected')).toBeNull());

    act(() => emit('device-connected', { name: 'Test Phone', serial: '1' }));
    expect(await screen.findByText('Test Phone connected')).toBeTruthy();
    act(() => emit('device-disconnected'));
    await waitFor(() => expect(screen.queryByText('Test Phone connected')).toBeNull());
});
