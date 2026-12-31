import {expect, test, type Page} from '@playwright/test';
import {scenes, show} from './scenes';

// What only a real web engine can show about the panes of the window: their sizes
// on screen, and dragging with a real pointer. Runs in Chromium and WebKit.
const photos = scenes.find(scene => scene.name === 'photos')!;

const open = async (page: Page, width: number, height: number) => {
    await page.setViewportSize({width, height});
    await show(page, photos, 'dark');
};
const widthOf = async (page: Page, selector: string) => (await page.locator(selector).boundingBox())!.width;
const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);

test('gives the photo at least half of a 1440 px window at first', async ({page}) => {
    await open(page, 1440, 900);

    expect(await widthOf(page, '.viewer-panel')).toBeGreaterThanOrEqual(720);
});

test('fits the smallest window with every pane open', async ({page}) => {
    await open(page, 1100, 700);

    await page.getByRole('button', {name: 'Inspector', exact: true}).click();

    expect(await overflow(page)).toBeLessThanOrEqual(0);
    expect(await widthOf(page, '.viewer-panel')).toBeGreaterThanOrEqual(300);
    const exportButton = (await page.getByRole('button', {name: 'Export (2)'}).boundingBox())!;
    expect(exportButton.x + exportButton.width).toBeLessThanOrEqual(1100);
});

test('resizes a pane by dragging its divider and with the arrow keys', async ({page}) => {
    await open(page, 1440, 900);
    const divider = page.getByRole('separator', {name: 'Grid width'});
    const before = await widthOf(page, 'main');
    const box = (await divider.boundingBox())!;

    await page.mouse.move(box.x + 2, box.y + 200);
    await page.mouse.down();
    await page.mouse.move(box.x + 102, box.y + 200, {steps: 5});
    await page.mouse.up();

    await expect.poll(() => widthOf(page, 'main')).toBe(before + 100);
    // A drag with the pointer must not leave the divider holding the arrow keys.
    await expect(divider).not.toBeFocused();
    await divider.press('ArrowLeft');
    await expect.poll(() => widthOf(page, 'main')).toBe(before + 84);
    await divider.dblclick();
    await expect.poll(() => widthOf(page, 'main')).toBe(before);
});

test('leaves out the EXIF card where it would cover the zoom buttons', async ({page}) => {
    await open(page, 1440, 900);
    await expect(page.getByText('EXIF metadata')).toBeHidden();
    await page.getByRole('button', {name: 'Info', exact: true}).click();
    await expect(page.getByText('EXIF metadata')).toBeVisible();

    await page.setViewportSize({width: 1100, height: 700});
    await page.getByRole('button', {name: 'Inspector', exact: true}).click();

    await expect(page.getByText('EXIF metadata')).toBeHidden();
});

const settings = (page: Page) => page.getByRole('region', {name: 'Settings', exact: true});
const openSettings = async (page: Page) => {
    await page.getByRole('button', {name: 'Settings', exact: true}).click();
    await expect(settings(page)).toBeVisible();
};

test('Escape closes the settings and leaves the photos behind them as they were', async ({page}) => {
    await open(page, 1280, 800);
    await page.keyboard.press('e');
    await page.keyboard.press('ControlOrMeta+a');
    const selected = page.locator('[aria-selected="true"]');
    await expect.poll(() => selected.count()).toBeGreaterThan(1);
    const before = await selected.count();

    await openSettings(page);
    // The search box has the focus at first, which the photo keys leave alone anyway.
    await settings(page).getByRole('button', {name: 'Appearance'}).click();
    await page.keyboard.press('Escape');

    await expect(settings(page)).toBeHidden();
    await expect(page.locator('.viewer-panel')).toBeVisible();
    expect(await selected.count()).toBe(before);
});

test('the grid keeps its place while the settings are open', async ({page}) => {
    await open(page, 1280, 800);
    const list = page.locator('.grid-panel');
    const scroll = () => list.evaluate(element => element.scrollTop);
    await list.evaluate(element => { element.scrollTop = 600; });
    await expect.poll(scroll).toBe(600);

    await openSettings(page);
    await page.getByRole('button', {name: 'Close settings'}).click();

    await expect(settings(page)).toBeHidden();
    // Time for a grid that measures itself again to move.
    await page.waitForTimeout(300);
    expect(await scroll()).toBe(600);
});
