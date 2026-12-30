import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import * as runtime from '../../wailsjs/runtime/runtime';
import { AIProgressModal } from '../components/AIProgressModal';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');

const handlers: Record<string, (data: unknown) => void> = {};

beforeEach(() => {
    vi.mocked(runtime.EventsOn).mockImplementation((name, callback) => {
        handlers[name] = callback;
        return () => {};
    });
    render(<AIProgressModal visible startError={null} onClose={vi.fn()} onComplete={vi.fn()} />);
    act(() => handlers['ai:step-started']({ step: 'describe', total: 12 }));
});
afterEach(cleanup);

it('shows that the model is checked, and only as long as that takes', () => {
    expect(screen.queryByRole('status')).toBeNull();
    act(() => handlers['vlm:model-check'](0));
    expect(screen.getByRole('status').textContent).toContain('Checking the AI model files: 0%');
    act(() => handlers['vlm:model-check'](42));
    expect(screen.getByRole('status').textContent).toContain('42%');
    act(() => handlers['vlm:model-check'](100));
    expect(screen.queryByRole('status')).toBeNull();
});

it('shows it in the small view too', async () => {
    act(() => handlers['vlm:model-check'](42));
    await userEvent.click(screen.getByTitle('Minimize'));
    expect(screen.getByText('Checking the AI model (42%)')).toBeTruthy();
    act(() => handlers['vlm:model-check'](100));
    expect(screen.getByText('Describing photos (AI) (0/12)')).toBeTruthy();
});
