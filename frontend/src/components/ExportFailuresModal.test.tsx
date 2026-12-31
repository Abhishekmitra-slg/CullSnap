import { expectFocusReturn } from '../focusReturn.testing';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import { ExportFailuresModal } from './ExportFailuresModal';

afterEach(cleanup);

const failure = (path: string, reason: string) => model.ExportFailure.createFrom({ path, reason });

describe('ExportFailuresModal', () => {
    it('lists each failed file by name with its reason', () => {
        render(
            <ExportFailuresModal
                onRetry={vi.fn()}
                exportedCount={1}
                failures={[failure('/photos/a.jpg', 'disk full'), failure('C:\\photos\\b.jpg', 'denied')]}
                onClose={vi.fn()}
            />,
        );
        expect(screen.getByRole('alertdialog', { name: '2 of 3 files not exported' })).toBeTruthy();
        expect(screen.getAllByRole('listitem').map(li => li.textContent)).toEqual([
            'a.jpgdisk full',
            'b.jpgdenied',
        ]);
    });

    it('shows the reason when the export could not run at all', () => {
        render(<ExportFailuresModal onRetry={vi.fn()} exportedCount={0} failures={[]} fatalError="no such folder" onClose={vi.fn()} />);
        expect(screen.getByRole('alertdialog', { name: 'Export failed' }).textContent).toContain('no such folder');
        expect(screen.queryByRole('list')).toBeNull();
    });

    it('closes on Escape', async () => {
        const onClose = vi.fn();
        render(<ExportFailuresModal onRetry={vi.fn()} exportedCount={0} failures={[]} fatalError="x" onClose={onClose} />);
        await userEvent.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledOnce();
    });

    it('stays on a click outside and gives the focus back', async () => {
        const onClose = vi.fn();
        render(<ExportFailuresModal onRetry={vi.fn()} exportedCount={0} failures={[]} fatalError="x" onClose={onClose} />);
        await userEvent.click(document.body);
        expect(onClose).not.toHaveBeenCalled();
        cleanup();
        await expectFocusReturn(close => <ExportFailuresModal onRetry={vi.fn()} exportedCount={0} failures={[]} fatalError="x" onClose={close} />, 'Close', 'alertdialog');
    });
});
