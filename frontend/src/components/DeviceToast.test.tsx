import { act, cleanup, render, screen, fireEvent } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { emit, reset } from '../hooks/fakeRuntime';
import { DeviceToast } from './DeviceToast';

vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('offers to import from the connected device until it is unplugged', () => {
    const onImport = vi.fn();
    render(<DeviceToast onImport={onImport} />);
    act(() => emit('device-connected', { name: 'Test Phone', serial: '1' }));
    fireEvent.click(screen.getByRole('button', { name: 'Import' }));
    expect(onImport).toHaveBeenCalledOnce();
    expect(screen.queryByText('Test Phone connected')).toBeNull();

    act(() => emit('device-connected', { name: 'Test Phone', serial: '1' }));
    act(() => emit('device-disconnected'));
    expect(screen.queryByText('Test Phone connected')).toBeNull();
});
