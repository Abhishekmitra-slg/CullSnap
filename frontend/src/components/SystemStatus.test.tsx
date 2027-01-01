import { cleanup, render, screen, fireEvent } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { SystemStatus } from './SystemStatus';

afterEach(cleanup);

it('shows the state of the description engine only while it is on', () => {
    const onClick = vi.fn();
    const status = { state: 'ready', modelName: 'Gemma', backend: 'llama.cpp' };
    const { rerender } = render(<SystemStatus vlmStatus={status} onVLMClick={onClick} />);
    fireEvent.click(screen.getByRole('button', { name: 'Description model: loaded' }));
    expect(onClick).toHaveBeenCalledOnce();

    rerender(<SystemStatus vlmStatus={{ ...status, state: 'off' }} onVLMClick={onClick} />);
    expect(screen.queryByRole('button')).toBeNull();
});
