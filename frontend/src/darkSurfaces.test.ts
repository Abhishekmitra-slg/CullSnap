import {describe, expect, it} from 'vitest';

// Some panels, dialogs and toasts are dark in both themes. They have to declare
// the dark theme, or the light theme draws near-black focus rings, buttons and
// text on them. This goes away with their hard-coded colours.
const sources = import.meta.glob<string>(['./**/*.tsx', '!./**/*.test.tsx'], {query: '?raw', import: 'default', eager: true});
const darkBackground = /background(?:Color)?: [^,\n]*(?:'#1[0-9a-f]{5}'|rgb\(24, 24, 27\)|rgba\(30, 30, 40)/;

describe('surfaces that are dark in both themes', () => {
    const dark = Object.entries(sources).filter(([, source]) => darkBackground.test(source));

    it('are found', () => {
        expect(dark.length).toBeGreaterThanOrEqual(4);
    });

    it.each(dark)('%s declares the dark theme', (_file, source) => {
        expect(source).toContain('data-theme="dark"');
    });

    it('include the AI panel and its menu, whose colours are in AIPanel.css', () => {
        for (const file of ['./components/AIPanel.tsx', './components/PersonMenu.tsx']) {
            expect(sources[file]).toContain('data-theme="dark"');
        }
    });
});
