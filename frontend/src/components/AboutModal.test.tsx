import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { expectFocusReturn } from '../focusReturn.testing';
import { AboutModal } from './AboutModal';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../hooks/useBackendEvent', () => ({ useBackendEvent: vi.fn() }));

afterEach(cleanup);
beforeEach(() => {
    vi.mocked(App.GetAboutInfo).mockResolvedValue({ version: 'v1', contributors: [] } as never);
});

describe('AboutModal', () => {
    it('can’t be closed while it loads', async () => {
        vi.mocked(App.GetAboutInfo).mockReturnValue(new Promise(() => {}));
        const onClose = vi.fn();
        render(<AboutModal onClose={onClose} />);
        await userEvent.keyboard('{Escape}');
        expect(screen.getByRole('dialog', { name: 'About CullSnap' }).textContent).toContain('Loading...');
        expect(screen.queryByRole('button')).toBeNull();
        expect(onClose).not.toHaveBeenCalled();
    });

    it('shows the licences when asked', async () => {
        render(<AboutModal onClose={vi.fn()} />);
        await userEvent.click(await screen.findByText('Licences'));
        expect(await screen.findByText(/^@base-ui\/react .*\(MIT\)$/)).toBeTruthy();
        expect(screen.getByText(/^github\.com\/wailsapp\/wails\/v2 .*\(MIT AND Apache-2\.0\)$/)).toBeTruthy();
    });

    it('gives the focus back', async () => {
        await expectFocusReturn(close => <AboutModal onClose={close} />, 'Close');
    });
});
