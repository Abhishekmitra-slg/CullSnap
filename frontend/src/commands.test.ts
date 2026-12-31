import { describe, expect, it } from 'vitest';
import readme from '../../README.md?raw';
import { COMMANDS, commandFor, readmeTable, type Command, type KeyPress } from './commands';

const press = (key: string, more: Partial<KeyPress & { repeat: boolean }> = {}) =>
    ({ key, code: '', shiftKey: false, metaKey: false, ctrlKey: false, altKey: false, ...more });
const onPage = (c: Command) => !c.zoom && !c.menu;
const idOf = (e: ReturnType<typeof press>) => commandFor(e, onPage)?.id;

describe('COMMANDS', () => {
    it('gives every command its own id', () => {
        expect(new Set(COMMANDS.map(c => c.id)).size).toBe(COMMANDS.length);
    });

    // A zoom command shares a key with a command of the page, which it goes before.
    it.each([['the page and the menu', (c: Command) => !c.zoom], ['zoom', (c: Command) => !!c.zoom]])(
        'shares no key within %s', (_, among) => {
            const keys = COMMANDS.filter(among).flatMap(c => c.keys ?? []);
            expect(keys).toEqual([...new Set(keys)]);
        });

    it('has no key of the menu that the page runs too', () => {
        expect(COMMANDS.filter(c => c.menu && c.run)).toEqual([]);
    });

    it('matches the table of keys in the README', () => {
        const table = readme.split('<!-- keys:start -->\n')[1].split('\n<!-- keys:end -->')[0];
        expect(table).toBe(readmeTable());
    });
});

describe('commandFor', () => {
    it.each<[string, ReturnType<typeof press>, string | undefined]>([
        ['a capital letter', press('P'), 'photo.pick'],
        ['Shift and a letter with its own command', press('P', { shiftKey: true }), 'photo.pick.next'],
        ['Shift and a letter without one', press('G', { shiftKey: true }), 'view.grid'],
        ['Shift and a digit on a US keyboard', press('#', { shiftKey: true, code: 'Digit3' }), 'photo.stars.3.next'],
        ['Shift and a digit on a German keyboard', press('§', { shiftKey: true, code: 'Digit3' }), 'photo.stars.3.next'],
        ['Shift and a digit on a French keyboard', press('3', { shiftKey: true, code: 'Digit3' }), 'photo.stars.3'],
        ['an unshifted digit key of a French keyboard', press('"', { code: 'Digit3' }), undefined],
        ['Shift and zero', press(')', { shiftKey: true, code: 'Digit0' }), undefined],
        ['Command and A', press('a', { metaKey: true }), 'go.select.all'],
        ['Command and P', press('p', { metaKey: true }), undefined],
        ['Command, Option and A', press('a', { metaKey: true, altKey: true }), undefined],
        ['Command and Z', press('z', { metaKey: true }), 'edit.undo'],
        ['Shift, Command and Z', press('z', { metaKey: true, shiftKey: true }), 'edit.redo'],
        ['the plus key', press('+', { ctrlKey: true, shiftKey: true }), 'view.cells.larger'],
        ['a mark key held down', press('p', { repeat: true }), undefined],
        ['an arrow held down', press('ArrowRight', { repeat: true }), 'go.right'],
    ])('reads %s', (_, event, id) => {
        expect(idOf(event)).toBe(id);
    });
});
