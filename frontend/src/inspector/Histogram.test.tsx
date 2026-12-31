import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { GetHistogram } from '../../wailsjs/go/app/App';
import { Histogram } from './Histogram';

vi.mock('../../wailsjs/go/app/App');

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

const counts = Array.from({ length: 256 }, (_, i) => (i % 64 === 0 ? 1000 : 10));

describe('Histogram', () => {
    it('draws the curves, and says for a RAW file what was counted', async () => {
        vi.mocked(GetHistogram).mockResolvedValue(counts);
        render(<Histogram path="/p/a.cr3" raw />);
        const drawn = await screen.findByRole('img');
        // The full end step does not set the height for the rest.
        expect(drawn.querySelector('polyline')!.getAttribute('points')).toContain('0,0.0 1,0.0');
        expect(screen.getByText('Histogram of the preview in the file')).toBeTruthy();
    });

    it('draws nothing when the photo cannot be counted', async () => {
        vi.mocked(GetHistogram).mockRejectedValue(new Error('gone'));
        render(<Histogram path="/p/a.jpg" raw={false} />);
        await vi.waitFor(() => expect(GetHistogram).toHaveBeenCalledWith('/p/a.jpg'));
        expect(screen.queryByRole('img')).toBeNull();
    });
});
