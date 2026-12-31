import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { app } from '../../wailsjs/go/models';
import { RejectsDialog } from './RejectsDialog';

const plan = app.RejectPlan.createFrom({
    id: 'p1', shots: [{ photo: '/a/1.jpg', files: ['/a/1.jpg'] }], files: 1, bytes: 5, partnersStay: 1,
    notFound: ['/a/2.jpg'], undoCount: 0,
});

function setup(loading = false) {
    const calls = { onPartners: vi.fn(), onConfirm: vi.fn(), onClose: vi.fn() };
    render(<RejectsDialog plan={plan} partners={false} loading={loading} {...calls} />);
    return calls;
}

describe('RejectsDialog', () => {
    it('says what moves and what is missing', () => {
        const { onConfirm, onPartners } = setup();
        expect(screen.getByText('1 rejected photo is not on the disk.')).toBeTruthy();
        fireEvent.click(screen.getByRole('checkbox'));
        expect(onPartners).toHaveBeenCalledWith(true);
        fireEvent.click(screen.getByRole('button', { name: 'Move rejects' }));
        expect(onConfirm).toHaveBeenCalled();
    });

    it('cannot be confirmed while the list is being made', () => {
        setup(true);
        expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Move rejects' }).disabled).toBe(true);
    });
});
