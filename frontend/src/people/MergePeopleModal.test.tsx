import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { expectFocusReturn } from '../focusReturn.testing';
import { MergePeopleModal } from './MergePeopleModal';

afterEach(cleanup);

const mia = { id: 1, label: 'Mia' };
const noah = { id: 2, label: 'Noah' };

describe('MergePeopleModal', () => {
    it('cancels with Escape, not with a click outside', async () => {
        const onCancel = vi.fn();
        render(<MergePeopleModal first={mia} second={noah} choices={[mia, noah]} onMerge={vi.fn()} onCancel={onCancel} />);
        await userEvent.click(document.body);
        expect(onCancel).not.toHaveBeenCalled();
        await userEvent.keyboard('{Escape}');
        expect(onCancel).toHaveBeenCalled();
        expect(screen.getByRole('button', { name: 'Merge as Noah' })).toBeTruthy();
    });

    it('gives the focus back', async () => {
        await expectFocusReturn(
            close => <MergePeopleModal first={mia} second={noah} choices={[mia]} onMerge={close} onCancel={close} />,
            'Cancel', 'alertdialog');
    });
});
