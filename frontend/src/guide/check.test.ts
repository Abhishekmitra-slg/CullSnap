// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { changes, gaps, readFacts, visibleWords, wordsOf, type Facts } from '../../scripts/guide.ts';
import type { Page } from './page';
import { PAGES } from './pages';

const real = readFacts();
const more = (change: Partial<Facts>): Facts => ({ ...real, ...change });
const withPage = (change: Partial<Page>): Page[] => PAGES.map(p => (p.id === 'undo' ? { ...p, ...change } : p));

describe('the guide', () => {
    it('explains everything that CullSnap has', () => {
        expect(gaps(real, PAGES)).toEqual([]);
    });

    it.each<[string, Facts, RegExp]>([
        ['a command', more({ commands: [...real.commands, { id: 'photo2.turn', title: 'Turn' }] }), /command "Turn"/],
        ['a setting', more({ settings: [...real.settings, { id: 'newOne', section: 'general', title: 'New' }] }), /setting "New"/],
        ['a method', more({ methods: [...real.methods, 'RotatePhoto'] }), /App\.RotatePhoto is on no page/],
        ['a screen', more({ files: { ...real.files, 'rotate/Rotate.tsx': ['Rotate'] } }), /rotate\/Rotate\.tsx shows words/],
        ['a page that a screen opens', more({ opened: ['nowhere'] }), /opens the page "nowhere"/],
    ])('fails for %s without a page', (_, facts, problem) => {
        expect(gaps(facts, PAGES)).toEqual([expect.stringMatching(problem)]);
    });

    it.each<[string, Partial<Page>, RegExp]>([
        ['a button', { text: 'Press **Fly away**.' }, /shows "Fly away"/],
        ['a key', { text: 'Press [key:photo.fly].' }, /no command "photo\.fly"/],
        ['a setting', { text: 'See [setting:fly].' }, /no setting "fly"/],
        ['a page', { text: 'See [page:fly].' }, /no page "fly"/],
        ['a method', { methods: ['Fly'] }, /no method App\.Fly/],
        ['a file', { sources: ['hooks/useHistory.ts', 'history.ts', 'fly.ts'] }, /src\/fly\.ts/],
    ])('fails for %s that is gone', (_, change, problem) => {
        expect(gaps(real, withPage(change))).toEqual([expect.stringMatching(problem)]);
    });
});

describe('a change of visible words', () => {
    const words = wordsOf(real);

    it('asks for the pages of that feature', () => {
        const file = 'export/ExportSheet.tsx';
        const found = changes({ ...words, [file]: [...words[file], 'As DNG'] }, words, PAGES);
        expect(found).toEqual([`${file} (pages: export)\n    + As DNG`]);
    });

    it('sees the help of a setting', () => {
        const found = changes({ ...words, 'setting theme': ['Look'] }, words, PAGES);
        expect(found).toEqual(['setting theme (pages: window)\n    + Look\n    - Theme']);
    });

    it('asks for nothing when nothing changed', () => {
        expect(changes(words, words, PAGES)).toEqual([]);
    });
});

describe('visibleWords', () => {
    it('takes what is shown, and not what is for the code or the log', () => {
        const source = `
            import x from 'A Module';
            type Kind = 'Some Kind';
            console.error('Not for people', e);
            document.querySelector('[role="menu"] button');
            const a = <p className="big text" title="A tip">Hello {name}, you have {n > 1 ? 'some photos' : 'one'}</p>;
            const b = \`Moved \${n} photos\`;
        `;
        expect(visibleWords('x.tsx', source)).toEqual(['A tip', 'Hello', 'Moved', ', you have', 'some photos'].sort());
    });
});
