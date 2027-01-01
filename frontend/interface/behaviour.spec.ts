// What the base components do in real engines, which jsdom can't show.
import {expect, test, type Page} from '@playwright/test';
import {show} from './scenes';

async function components(page: Page) {
    await page.goto('/gallery.html?scene=components');
}

const focusedText = (page: Page) => page.evaluate(() => document.activeElement?.textContent);

test('a dialog takes the focus, keeps it, and gives it back after Escape', async ({page}) => {
    await components(page);
    await page.getByRole('button', {name: 'Open dialog'}).focus();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect.poll(() => page.evaluate(() => !!document.activeElement?.closest('[role=dialog]'))).toBe(true);

    for (let i = 0; i < 6; i++) {
        await page.keyboard.press('Tab');
        expect(await page.evaluate(() => !!document.activeElement?.closest('[role=dialog]')
            || !!document.activeElement?.hasAttribute('data-base-ui-focus-guard'))).toBe(true);
    }
    await page.keyboard.press('Escape');

    await expect(dialog).toBeHidden();
    await expect.poll(() => focusedText(page)).toBe('Open dialog');
});

test('a menu is worked with the keyboard and its keys stay in it', async ({page}) => {
    await components(page);
    await page.evaluate(() => window.addEventListener('keydown', event => {
        if ('s3'.includes(event.key)) document.body.dataset.leaked = event.key;
    }));
    await page.getByRole('button', {name: 'Open menu'}).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('menu')).toBeVisible();

    await page.keyboard.press('s');
    await page.keyboard.press('3');
    await page.keyboard.press('Escape');

    await expect(page.getByRole('menu')).toBeHidden();
    await expect.poll(() => focusedText(page)).toBe('Open menu');
    expect(await page.evaluate(() => document.body.dataset.leaked)).toBeUndefined();
});

test('the keys of an open menu are not photo shortcuts, also before the menu sees them', async ({page}) => {
    await components(page);
    await page.getByRole('button', {name: 'Open menu'}).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('menuitem', {name: /Open folder/})).toBeFocused();
    // Listens in the capture phase, as the zoom does, and asks what the app asks.
    await page.evaluate(() => window.addEventListener('keydown', () => {
        if (!document.querySelector('[aria-modal="true"], [role="menu"]')) document.body.dataset.leaked = 'yes';
    }, true));

    for (const key of ['ArrowLeft', 'ArrowRight', 'z', 'f', 'Shift+ArrowRight', 'Escape']) {
        await page.keyboard.press(key);
    }

    await expect(page.getByRole('menu')).toBeHidden();
    expect(await page.evaluate(() => document.body.dataset.leaked)).toBeUndefined();
});

test('the time of a toast stops while the window is in the background', async ({page}) => {
    await page.clock.install();
    await components(page);
    await page.getByRole('button', {name: 'Show a short toast'}).click();
    await expect(page.getByText('Saved')).toBeVisible();

    await page.evaluate(() => window.dispatchEvent(new FocusEvent('blur')));
    await page.clock.fastForward(20_000);
    await expect(page.getByText('Saved')).toBeVisible();

    await page.evaluate(() => window.dispatchEvent(new FocusEvent('focus')));
    await page.clock.runFor(6_000);
    await expect(page.getByText('Saved')).toBeHidden();
});

test('a select is worked with the keyboard and gives the focus back', async ({page}) => {
    await components(page);
    const box = page.getByRole('combobox', {name: 'Theme'});
    await box.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('listbox')).toBeVisible();
    await expect.poll(() => focusedText(page)).toBe('Dark');

    await page.keyboard.press('Escape');

    await expect(page.getByRole('listbox')).toBeHidden();
    await expect.poll(() => page.evaluate(() => document.activeElement?.getAttribute('role'))).toBe('combobox');
});

// The grid draws its rows only where there is a layout, which jsdom has not.
test('Shift and Ctrl clicks select several photos, and a plain click one', async ({page}) => {
    await show(page, {name: 'selection', folder: true}, 'dark');
    const cells = page.locator('.thumbnail-card');
    const bar = page.getByRole('toolbar', {name: 'Selected photos'});

    await cells.nth(1).click();
    await cells.nth(4).click({modifiers: ['Shift']});
    await expect(bar).toContainText('4 selected');
    await cells.nth(2).click({modifiers: ['Control']});
    await expect(bar).toContainText('3 selected');
    // One line, also where the grid is at its narrowest.
    await page.setViewportSize({width: 1100, height: 700});
    await expect.poll(async () => (await bar.boundingBox())!.height).toBeLessThan(48);
    await expect.poll(() => bar.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(0);
    await cells.nth(0).click();

    await expect(bar).toBeHidden();
});

test('a wide table scrolls in its own box in the narrowest conversation', async ({page}) => {
    await page.goto('/gallery.html?scene=assistant-narrow&theme=dark');
    const table = page.getByRole('group', {name: 'Table'}).last();
    await expect(table).toBeVisible();
    const sizes = await table.evaluate(box => {
        const list = box.closest('[aria-label="Conversation"]')!;
        return {box: box.scrollWidth - box.clientWidth, list: list.scrollWidth - list.clientWidth};
    });
    expect(sizes.box).toBeGreaterThan(0);
    expect(sizes.list).toBe(0);
});

test('a face reached by the keyboard at 100% is shown without scrolling the photo view', async ({page}) => {
    await show(page, {name: 'face-boxes', backend: 'face-boxes', folder: true}, 'dark');
    await page.getByRole('button', {name: 'Inspector', exact: true}).click();
    await page.getByRole('button', {name: 'Face boxes'}).click();
    await page.keyboard.press('z');
    const far = page.getByRole('button', {name: 'Face, 60% sharpness'});

    await far.focus();

    const view = page.locator('.viewer-image-container');
    await expect(far).toBeInViewport({ratio: 1});
    await expect.poll(() => view.evaluate(element => [element.scrollLeft, element.scrollTop])).toEqual([0, 0]);
    const [inner, outer] = await Promise.all([far.boundingBox(), view.boundingBox()]);
    expect(inner!.x).toBeGreaterThanOrEqual(outer!.x);
    expect(inner!.x + inner!.width).toBeLessThanOrEqual(outer!.x + outer!.width);
});

test('the Picked bar leaves the file name free in a narrow view', async ({page}) => {
    await show(page, {name: 'narrow', folder: true, viewport: {width: 1100, height: 700}}, 'dark');
    await page.getByRole('button', {name: 'Inspector', exact: true}).click();
    await page.keyboard.press('ArrowRight');

    const [bar, name] = await Promise.all([page.locator('.viewer-selected-bar.visible').boundingBox(), page.locator('.viewer-info-overlay').boundingBox()]);
    expect(name!.y).toBeGreaterThanOrEqual(bar!.y + bar!.height);
});

test('in high contrast the current photo, the open view and the scores can be seen', async ({page}) => {
    await page.emulateMedia({forcedColors: 'active', colorScheme: 'dark'});
    await show(page, {name: 'contrast', folder: true}, 'dark');
    await page.getByRole('button', {name: 'Inspector', exact: true}).click();
    const outline = (element: Element) => getComputedStyle(element).outlineWidth;

    // The current cell has a ring and an edge that the other cells do not.
    const edge = (element: Element) => getComputedStyle(element).borderTopColor;
    const current = page.locator('[role=gridcell][aria-current]');
    const other = page.locator('[role=gridcell]:not([aria-current])').first();
    await expect(current).toHaveCSS('outline-style', 'solid');
    expect(await current.evaluate(edge)).not.toBe(await other.evaluate(edge));
    await expect.poll(() => page.getByRole('button', {name: /^Cull/}).evaluate(outline)).toBe('3px');
    const bar = page.getByRole('region', {name: 'AI opinion'}).locator('[class*=fill]').first();
    await expect(bar).toHaveCSS('background-color', 'rgb(255, 255, 255)');
});
