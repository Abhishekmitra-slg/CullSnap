import {readFileSync, writeFileSync} from 'node:fs';
import {fileURLToPath} from 'node:url';
import AxeBuilder from '@axe-core/playwright';
import {expect, test} from '@playwright/test';
import {scenes, show} from './scenes';

// The WCAG 2.2 A and AA faults the old screens have today, as the number of
// elements per rule. The list may only shrink: fixing a fault fails the test
// until the list is renewed with scripts/interface-tests.sh --update.
const file = fileURLToPath(new URL('./axe-known.json', import.meta.url));
type Known = Record<string, Record<string, number>>;
const read = (): Known => JSON.parse(readFileSync(file, 'utf8')) as Known;

for (const theme of ['dark', 'light'] as const) {
    for (const scene of scenes) {
        test(`${scene.name} has no new accessibility fault, ${theme}`, async ({page}, info) => {
            await show(page, scene, theme);
            const {violations} = await new AxeBuilder({page})
                .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
                .analyze();
            const found = Object.fromEntries(violations.map(v => [v.id, v.nodes.length]).sort());
            const key = `${scene.name}-${theme}`;

            // The base components and the assistant have no faults, and may not get any.
            if (info.config.updateSnapshots === 'changed' && !scene.components && !scene.assistant) {
                writeFileSync(file, `${JSON.stringify({...read(), [key]: found}, null, 2)}\n`);
                return;
            }
            const details = violations.flatMap(v => v.nodes.map(n => `${v.id}: ${n.target.join(' ')}`)).join('\n');
            expect(found, details).toEqual(read()[key] ?? {});
        });
    }
}
