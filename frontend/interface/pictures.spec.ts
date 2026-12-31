import {expect, test} from '@playwright/test';
import {scenes, show} from './scenes';

for (const theme of ['dark', 'light'] as const) {
    for (const scene of scenes) {
        test(`${scene.name} looks as pictured, ${theme}`, async ({page}) => {
            const errors = await show(page, scene, theme);

            await expect(page).toHaveScreenshot(`${scene.name}-${theme}.png`);
            expect(errors).toEqual([]);
        });
    }
}
