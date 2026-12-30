import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as runtime from '../../wailsjs/runtime/runtime';
import { AIProgressModal } from './AIProgressModal';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');

const handlers: Record<string, (data: unknown) => void> = {};

beforeEach(() => {
    vi.mocked(runtime.EventsOn).mockImplementation((name, callback) => {
        handlers[name] = callback;
        return () => {};
    });
});
afterEach(cleanup);

function finish(event: object) {
    render(<AIProgressModal visible startError={null} onClose={vi.fn()} onComplete={vi.fn()} />);
    act(() => handlers['ai:complete']({ scored: 0, faces: 0, clusters: 0, topScore: 0, ...event }));
}

describe('end of an AI analysis', () => {
    it('says that it was cancelled and what is missing', () => {
        finish({ cancelled: true, undescribed: 7 });
        expect(screen.getByText('Analysis cancelled')).toBeTruthy();
        expect(screen.queryByText('Analysis complete')).toBeNull();
        expect(screen.getByText(/^7 photos have no description yet/)).toBeTruthy();
    });

    it('says nothing about descriptions when none are missing', () => {
        finish({ described: 8 });
        expect(screen.getByText('Analysis complete')).toBeTruthy();
        expect(screen.queryByText(/no description/)).toBeNull();
    });

    it('does not promise another try for a photo that keeps failing', () => {
        finish({ undescribable: 1 });
        expect(screen.getByText(/^1 photo has no description because the AI failed on it/)).toBeTruthy();
        expect(screen.queryByText(/to continue/)).toBeNull();
    });
});
