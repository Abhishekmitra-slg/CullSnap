import {cleanup, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it} from 'vitest';
import {Kbd} from './Kbd';

afterEach(cleanup);

describe('Kbd', () => {
    it('shows the key', () => {
        render(<Kbd keys="p" />);

        expect(screen.getByText('P').tagName).toBe('KBD');
    });
});
