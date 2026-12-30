import {afterEach, describe, expect, it, vi} from 'vitest';
import {shortcutLabel} from './platform';

afterEach(() => vi.restoreAllMocks());

describe.each([
    ['Mozilla/5.0 (Macintosh)', 'mod+k', '⌘K'],
    ['Mozilla/5.0 (Macintosh)', 'shift+mod+z', '⇧⌘Z'],
    ['Mozilla/5.0 (Macintosh)', 's', 'S'],
    ['Mozilla/5.0 (Windows NT 10.0)', 'mod+k', 'Ctrl+K'],
    ['Mozilla/5.0 (X11; Linux)', 'mod+,', 'Ctrl+,'],
    ['Mozilla/5.0 (Windows NT 10.0)', 'escape', 'Esc'],
])('shortcutLabel on %s', (agent, keys, label) => {
    it(`writes ${keys} as ${label}`, () => {
        vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);

        expect(shortcutLabel(keys)).toBe(label);
    });
});
