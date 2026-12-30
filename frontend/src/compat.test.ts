import {describe, expect, it, vi} from 'vitest';
import {addHasOwn, type HasOwnHolder} from './compat';

describe('addHasOwn', () => {
    it('defines hasOwn where it is missing', () => {
        const holder: HasOwnHolder = {};

        addHasOwn(holder);

        const hasOwn = holder.hasOwn!;
        expect(hasOwn({a: undefined}, 'a')).toBe(true);
        expect(hasOwn({}, 'toString')).toBe(false);
        expect(hasOwn(Object.create(null) as object, 'a')).toBe(false);
    });

    it('keeps the web view’s own hasOwn', () => {
        const own = vi.fn();
        const holder: HasOwnHolder = {hasOwn: own};

        addHasOwn(holder);

        expect(holder.hasOwn).toBe(own);
    });
});
