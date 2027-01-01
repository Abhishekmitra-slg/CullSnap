// @vitest-environment node
import {describe, expect, it} from 'vitest';
import {readFacts, wordsOf} from '../scripts/guide';
import {PAGES} from './guide/pages';
import {SETTINGS} from './settings/settings';

// Our own words for the machinery, and words that meant two things. See the AI
// wording rules: a person reads "description model", "agreement" and "budget".
const FORBIDDEN = /\b(engines?|agents?|harness|MCP|LLM|VLM|inferences?|AI models?|AI scoring|cloud AI|monthly limit)\b/i;

// macOS asks for a permission to control Photos, which is its word.
const MACOS = ['add/PermissionHelp.tsx', 'add/useImports.ts'];

describe('the words for AI', () => {
    it('keeps them out of the screens', () => {
        const found = Object.entries(wordsOf(readFacts()))
            // The settings list also holds search words, and is read below.
            .filter(([name]) => !name.startsWith('guide/') && name !== 'settings/settings.ts' && !name.startsWith('gallery/'))
            .flatMap(([name, words]) => words
                .filter(line => FORBIDDEN.test(line) || (!MACOS.includes(name) && /\bpermission\b/i.test(line)))
                // Names that the code passes around, not shown to anyone.
                .filter(line => /\s/.test(line))
                .map(line => `${name}: ${line}`));
        expect(found).toEqual([]);
    });

    it('keeps them out of the settings and the guide', () => {
        const shown = [
            ...SETTINGS.flatMap(s => [s.title, 'help' in s ? s.help : '']),
            ...PAGES.flatMap(p => [p.title, p.summary, p.text]),
        ];
        expect(shown.filter(text => FORBIDDEN.test(text) || /\bpermission\b/i.test(text))).toEqual([]);
    });
});
