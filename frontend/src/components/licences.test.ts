// @vitest-environment node
import { execFileSync } from 'node:child_process';
import { describe, expect, it } from 'vitest';
import licences from './licences.json';

describe('the licence list', () => {
    it('is up to date with what is built in', () => {
        expect(() => execFileSync(process.execPath, ['scripts/licences.mjs', '--check'], { stdio: 'pipe' })).not.toThrow();
    });

    it('names the font and the parts of the window', () => {
        const names = licences.map(entry => entry.name);
        expect(names).toEqual(expect.arrayContaining(['@base-ui/react', '@fontsource-variable/inter', 'react']));
        expect(licences.every(entry => entry.text.length > 200)).toBe(true);
    });
});
