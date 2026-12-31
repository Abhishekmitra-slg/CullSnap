import {expect, type Page} from '@playwright/test';

/** One state of the app that is pictured and checked. */
export interface Scene {
    name: string;
    /** What the stand-in backend answers, see src/gallery/fakeBackend.ts. */
    backend?: 'whats-new' | 'imports-move';
    /** Whether the Harbour folder is opened first. */
    folder?: boolean;
    /** The clicks that lead to the state. */
    open?: (page: Page) => Promise<unknown>;
}

const dialog = (page: Page) => expect(page.getByRole('dialog')).toBeVisible();
const press = (name: string) => async (page: Page) => {
    await page.getByRole('button', {name, exact: true}).or(page.getByTitle(name, {exact: true})).first().click();
    await dialog(page);
};

export const scenes: Scene[] = [
    {name: 'empty'},
    {name: 'photos', folder: true},
    {name: 'settings', folder: true, open: press('Settings')},
    {name: 'help', folder: true, open: press('Help')},
    {name: 'about', folder: true, open: press('About')},
    {name: 'cloud', folder: true, open: press('Cloud Albums')},
    {name: 'export-name', folder: true, open: press('Export (2)')},
    {name: 'ai-panel', folder: true, open: page => page.getByTitle('Toggle AI Panel (⌘I)').click()},
    {name: 'whats-new', backend: 'whats-new', open: dialog},
    {name: 'imports-move', backend: 'imports-move', open: dialog},
];

export type Theme = 'dark' | 'light';

/**
 * Opens a scene and waits until it is still. The returned list collects every
 * error the page reports, which includes calls the stand-in has no answer for.
 */
export async function show(page: Page, scene: Scene, theme: Theme): Promise<string[]> {
    const errors: string[] = [];
    page.on('pageerror', error => errors.push(error.message));
    page.on('console', message => {
        if (message.type() === 'error') errors.push(message.text());
    });
    // The export folder is named after the time.
    await page.clock.setFixedTime(new Date('2026-10-04T18:30:00Z'));
    await page.goto(`/gallery.html?scene=${scene.backend ?? 'default'}`);

    // The sidebar's button is behind any dialog that opens at start.
    if (theme === 'light') await page.getByTitle('Switch to light mode').dispatchEvent('click');
    if (scene.folder) {
        await page.getByRole('button', {name: 'Open Folder'}).click();
        await expect(page.getByRole('button', {name: 'Export (2)'})).toBeVisible();
    }
    await scene.open?.(page);
    await page.evaluate(() => document.fonts.ready);
    // No photo is still loading.
    await page.waitForFunction(() => [...document.images].every(image => image.complete));
    return errors;
}
