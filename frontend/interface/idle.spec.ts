import {expect, test, type Page} from '@playwright/test';
import {scenes, show} from './scenes';

// An animation that never ends makes the web view draw without pause, and on
// macOS its memory then grows. Nothing may move while nothing happens: only what
// says that it is working (a busy button, progress of unknown length) may.
const running = (page: Page) => page.evaluate(() => document.getAnimations()
    .filter(animation => animation.playState === 'running'
        && !(animation.effect as KeyframeEffect | null)?.target?.closest('[aria-busy], [role=progressbar]:not([aria-valuenow])'))
    .map(animation => {
        const target = (animation.effect as KeyframeEffect | null)?.target;
        return target ? `${target.tagName} ${target.getAttribute('class') ?? ''}` : 'unknown';
    }));

for (const scene of scenes) {
    test(`${scene.name} is still when idle`, async ({page}) => {
        await show(page, scene, 'dark');

        await page.waitForTimeout(2000);

        expect(await running(page)).toEqual([]);
    });

    test(`${scene.name} is still at once with reduced motion`, async ({page, browserName}) => {
        test.skip(browserName !== 'chromium');
        await page.emulateMedia({reducedMotion: 'reduce'});

        await show(page, scene, 'dark');

        expect(await running(page)).toEqual([]);
    });
}
