import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { OpenLog } from '../../wailsjs/go/app/App';
import { ErrorBoundary } from './ErrorBoundary';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);

function Broken(): never {
    throw new Error('bad photo data');
}

describe('ErrorBoundary', () => {
    it('shows its children while nothing is wrong', () => {
        render(<ErrorBoundary><p>photos</p></ErrorBoundary>);
        expect(screen.getByText('photos')).toBeTruthy();
    });

    it('shows the error and opens the log instead of leaving a blank window', async () => {
        // React reports the error on the console, which would only be noise here.
        vi.spyOn(console, 'error').mockImplementation(() => {});
        render(<ErrorBoundary><Broken /></ErrorBoundary>);

        expect(screen.getByRole('alert').textContent).toContain('bad photo data');
        await userEvent.click(screen.getByRole('button', { name: 'Open log' }));
        expect(OpenLog).toHaveBeenCalledOnce();
    });
});
