import {cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, expect, it, vi} from 'vitest';
import {Composer} from './Composer';

afterEach(cleanup);

const photos = [{name: 'beach.jpg', path: '/s/beach.jpg'}, {name: 'boat.jpg', path: '/s/boat.jpg'}];

function type(value: string) {
    const field = screen.getByRole<HTMLTextAreaElement>('textbox');
    fireEvent.change(field, {target: {value, selectionStart: value.length}});
    return field;
}

it('completes a photo after @ and sends its path', () => {
    const onSend = vi.fn();
    render(<Composer name="Claude" busy={false} photos={photos} onSend={onSend} onLeave={vi.fn()} />);
    const field = type('compare @b');
    expect(screen.getAllByRole('option')).toHaveLength(2);

    fireEvent.keyDown(field, {key: 'ArrowDown'});
    fireEvent.keyDown(field, {key: 'Enter'});
    expect(field.value).toBe('compare boat.jpg ');
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onSend).not.toHaveBeenCalled();

    fireEvent.keyDown(field, {key: 'Enter'});
    expect(onSend).toHaveBeenCalledWith('compare boat.jpg', ['/s/boat.jpg']);
});

it('closes the list with Escape and stays in the field', () => {
    const onLeave = vi.fn();
    render(<Composer name="Claude" busy={false} photos={photos} onSend={vi.fn()} onLeave={onLeave} />);
    const field = type('@be');
    fireEvent.keyDown(field, {key: 'Escape'});
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onLeave).not.toHaveBeenCalled();
});
