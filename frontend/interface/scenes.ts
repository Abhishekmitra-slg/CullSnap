import {expect, type Page} from '@playwright/test';

/** One state of the app that is pictured and checked. */
export interface Scene {
    name: string;
    /** What the stand-in backend answers, see src/gallery/fakeBackend.ts. */
    backend?: 'whats-new' | 'imports-move' | 'work' | 'rating-question' | 'keys-hint' | 'add-device' | 'assistants-review' | 'people' | 'face-boxes' | 'stacks'
        | 'ai' | 'ai-off' | 'ai-new' | 'ai-key' | 'ai-failing' | 'ai-consent'
        | 'run' | 'run-low' | 'run-unpriced' | 'run-sending' | 'ai-usage' | 'ai-usage-calm' | 'ai-usage-out'
        | 'ai-instructions' | 'ai-prompt' | 'assistants' | 'assistants-own' | 'programs' | 'asked';
    /** Whether the Harbour folder is opened first. */
    folder?: boolean;
    /** The window's size, if not the usual one. */
    viewport?: {width: number; height: number};
    /** The clicks that lead to the state. */
    open?: (page: Page) => Promise<unknown>;
    /** The gallery page of the base components instead of the app. */
    components?: boolean;
    /** A gallery page of the assistant, which the app does not show yet. */
    assistant?: 'assistant' | 'assistant-cards' | 'assistant-narrow' | 'assistant-own' | 'assistant-own-ready';
}

const dialog = (page: Page) => expect(page.getByRole('dialog')).toBeVisible();
const press = (name: string) => async (page: Page) => {
    await page.getByRole('button', {name, exact: true}).or(page.getByTitle(name, {exact: true})).first().click();
    await dialog(page);
};

const aiPage = async (page: Page, name: string) => {
    await page.getByRole('button', {name: 'Settings', exact: true}).click();
    await page.getByRole('button', {name, exact: true}).click();
};
const aiSettings = async (page: Page) => {
    await aiPage(page, 'AI analysis');
    await expect(page.getByRole('radiogroup', {name: 'Describe photos with'})).toBeVisible();
};
const providerList = async (page: Page) => {
    await aiPage(page, 'AI providers');
    await expect(page.getByRole('button', {name: 'Add a provider…'})).toBeVisible();
};
const providerSheet = (button: string) => async (page: Page) => {
    await providerList(page);
    await page.getByRole('button', {name: button}).click();
    await dialog(page);
};
const testedSheet = async (page: Page, outcome: RegExp) => {
    await providerSheet('Edit OpenAI')(page);
    await page.getByRole('button', {name: 'Test connection'}).click();
    await expect(page.getByText(outcome)).toBeVisible();
    await page.mouse.move(0, 0);
};

const programs = async (page: Page) => {
    await aiPage(page, 'Connected programs');
    await page.getByRole('button', {name: 'Details of Claude Code'}).click();
    await expect(page.getByRole('button', {name: 'Copy', exact: true})).toBeVisible();
    await page.mouse.move(0, 0);
};

const assistants = async (page: Page) => {
    await aiPage(page, 'Assistants');
    const heading = page.getByRole('group', {name: 'Codex'});
    await heading.scrollIntoViewIfNeeded();
    await expect(heading).toBeVisible();
    await page.mouse.move(0, 0);
};

const runSheet = async (page: Page) => {
    await page.getByRole('button', {name: 'Analyze with AI'}).click();
    await expect(page.getByRole('button', {name: /^Send /})).toBeEnabled();
    await page.mouse.move(0, 0);
};

// Opens the settings and searches them. Their titles are not drawn before the
// search: Chromium can leave behind the soft edge of a letter that hangs out to
// the left of its text when the text goes away, which put two pixels beside the
// list into the picture on one run in many. Drawing the page anew afterwards did
// not clear them, so they must never be drawn.
async function searchSettings(page: Page, words: string) {
    const untitled = await page.addStyleTag({content: '[id^="setting-"] { visibility: hidden }'});
    await page.getByRole('button', {name: 'Settings', exact: true}).click();
    await page.getByRole('searchbox', {name: 'Search settings'}).fill(words);
    await untitled.evaluate(style => (style as HTMLStyleElement).remove());
}

export const scenes: Scene[] = [
    {name: 'empty'},
    {name: 'photos', folder: true},
    {name: 'keys-hint', backend: 'keys-hint', folder: true},
    {name: 'rating-question', backend: 'rating-question', folder: true},
    {name: 'stack', backend: 'stacks', folder: true},
    {name: 'stack-open', backend: 'stacks', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Show the stack of 4'}).click();
        await expect(page.getByRole('button', {name: 'Close the stack of 4'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'compare', folder: true, open: async page => {
        await page.keyboard.press('c');
        await expect(page.getByRole('region', {name: 'Compare'})).toBeVisible();
    }},
    {name: 'compare-three', folder: true, open: async page => {
        await page.keyboard.press('Shift+ArrowRight');
        await page.keyboard.press('Shift+ArrowRight');
        await page.keyboard.press('c');
        await expect(page.getByRole('region', {name: 'Compare'}).getByRole('group')).toHaveCount(3);
    }},
    {name: 'compare-six', folder: true, open: async page => {
        await page.keyboard.press('Control+a');
        await page.keyboard.press('c');
        await expect(page.getByRole('group', {name: 'Other photos to compare'})).toBeVisible();
    }},
    {name: 'compare-similar', backend: 'stacks', folder: true, open: async page => {
        await page.getByRole('button', {name: /^Similar shots/}).click();
        await expect(page.getByText('Group 1 of 1')).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'compare-similar-move', backend: 'stacks', folder: true, open: async page => {
        await page.getByRole('button', {name: /^Similar shots/}).click();
        await page.getByRole('button', {name: /^Move \d+ similar shots?/}).click();
        await dialog(page);
        await page.mouse.move(0, 0);
    }},
    {name: 'settings', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Settings', exact: true}).click();
        await expect(page.getByRole('checkbox', {name: 'Save star ratings beside the photos'})).toBeVisible();
    }},
    {name: 'settings-search', folder: true, open: async page => {
        await searchSettings(page, 'cloud');
        await expect(page.getByText(/512\.0 MB|500\.0 MB/)).toBeVisible();
    }},
    // A provider with the person's own key: the settings block, the sheet and the agreement.
    {name: 'ai-overview', backend: 'ai', folder: true, open: async page => {
        await aiPage(page, 'AI');
        await expect(page.getByRole('button', {name: /^AI providers OpenAI/})).toBeVisible();
    }},
    {name: 'ai-analysis', backend: 'ai', folder: true, open: aiSettings},
    {name: 'ai-providers', backend: 'ai', folder: true, open: providerList},
    {name: 'ai-sheet-empty', backend: 'ai-new', folder: true, open: providerSheet('Add a provider…')},
    {name: 'ai-sheet-key', backend: 'ai-key', folder: true, open: async page => {
        await providerSheet('Edit OpenAI')(page);
        await expect(page.getByRole('combobox', {name: 'Model'})).toBeVisible();
    }},
    {name: 'ai-sheet-failed', backend: 'ai-failing', folder: true, open: page => testedSheet(page, /refused the key/)},
    {name: 'ai-sheet-tested', backend: 'ai-key', folder: true, open: page => testedSheet(page, /^Works\./)},
    {name: 'ai-consent', backend: 'ai-consent', folder: true, open: async page => {
        await providerList(page);
        await page.getByRole('button', {name: 'Review: OpenAI'}).click();
        await expect(page.getByRole('button', {name: 'Agree to send photos to OpenAI'})).toBeVisible();
    }},
    // After a test that worked, without permission yet: the sheet leads on to it.
    {name: 'ai-sheet-permission', backend: 'ai-consent', folder: true, open: async page => {
        await testedSheet(page, /^Works\./);
        await expect(page.getByRole('button', {name: 'Continue to agreement'})).toBeVisible();
    }},
    {name: 'ai-sheet-remove', backend: 'ai-key', folder: true, open: async page => {
        await providerSheet('Edit OpenAI')(page);
        await page.getByRole('button', {name: 'Remove provider…'}).click();
        await expect(page.getByRole('alertdialog')).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'ai-providers-off', backend: 'ai-off', folder: true, open: async page => {
        await aiPage(page, 'AI providers');
        await expect(page.getByRole('button', {name: 'Withdraw agreement for OpenAI'})).toBeVisible();
    }},
    // The person's own programs: what one may do, what it is given, and adding one.
    {name: 'programs', backend: 'programs', folder: true, open: programs},
    // Closed rows: used, paused and not used yet.
    {name: 'program-list', backend: 'programs', folder: true, open: async page => {
        await aiPage(page, 'Connected programs');
        await expect(page.getByText(/Not used yet/)).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'program-connect', backend: 'programs', folder: true, open: async page => {
        await programs(page);
        await page.getByRole('button', {name: 'Remove the command'}).scrollIntoViewIfNeeded();
        await page.mouse.move(0, 0);
    }},
    // A wider folder choice that is marked and not yet in force.
    {name: 'program-folders', backend: 'programs', folder: true, open: async page => {
        await programs(page);
        await page.getByRole('radio', {name: /Every folder I have opened/}).check();
        await page.getByRole('button', {name: 'Keep as it is'}).scrollIntoViewIfNeeded();
        await page.mouse.move(0, 0);
    }},
    {name: 'program-add', backend: 'programs', folder: true, open: async page => {
        await aiPage(page, 'Connected programs');
        await page.getByRole('button', {name: 'Add a program…'}).click();
        await dialog(page);
        await expect(page.getByText(/where it sends your photos/)).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // The separate programs: their rows, the terms before an install and what they would see.
    {name: 'assistants', backend: 'assistants', folder: true, open: assistants},
    {name: 'assistant-install', backend: 'assistants', folder: true, open: async page => {
        await assistants(page);
        await page.getByRole('group', {name: 'Codex'}).getByRole('button', {name: 'Install'}).click();
        await dialog(page);
        await expect(page.getByRole('checkbox')).toBeVisible();
    }},
    {name: 'assistant-setup', backend: 'assistants', folder: true, open: async page => {
        await assistants(page);
        await page.getByRole('group', {name: 'Codex'}).getByRole('button', {name: 'Install'}).click();
        await page.getByRole('checkbox').check();
        await page.getByRole('dialog').getByRole('button', {name: 'Install', exact: true}).click();
        await expect(page.getByRole('button', {name: 'Add Codex'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'assistant-setup-end', backend: 'assistants', folder: true, open: async page => {
        await assistants(page);
        await page.getByRole('group', {name: 'Codex'}).getByRole('button', {name: 'Install'}).click();
        await page.getByRole('checkbox').check();
        await page.getByRole('dialog').getByRole('button', {name: 'Install', exact: true}).click();
        const end = page.getByText(/at any time\.$/);
        await end.scrollIntoViewIfNeeded();
        await expect(end).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // CullSnap's own assistant, which is not offered yet: its row and its sheet.
    {name: 'own-assistant', backend: 'assistants-own', folder: true, open: async page => {
        await aiPage(page, 'Assistants');
        const row = page.getByRole('group', {name: 'CullSnap’s assistant'});
        await row.scrollIntoViewIfNeeded();
        await expect(row.getByRole('button', {name: 'Set up'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'own-assistant-sheet', backend: 'assistants-own', folder: true, open: async page => {
        await aiPage(page, 'Assistants');
        await page.getByRole('button', {name: 'Set up'}).click();
        await expect(page.getByRole('button', {name: 'Agree to send photos to OpenAI'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // The tab of the inspector, once an assistant has been added.
    {name: 'assistant-tab', backend: 'assistants', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector'}).click();
        await page.getByRole('tab', {name: 'Assistant'}).click();
        await expect(page.getByRole('textbox', {name: 'Ask Gemini CLI'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // At its narrowest the inspector still has to hold the four tabs.
    {name: 'assistant-tab-narrow', backend: 'assistants', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector'}).click();
        await page.getByRole('tab', {name: 'Assistant'}).click();
        const divider = page.getByRole('separator', {name: /Inspector/});
        for (let i = 0; i < 6; i++) await divider.press('ArrowRight');
        await expect(divider).toHaveAttribute('aria-valuenow', '260');
        await divider.blur();
        await page.mouse.move(0, 0);
    }},
    // Suggestions that wait: marks in the grid, then the review of them.
    {name: 'assistant-suggestions', backend: 'assistants-review', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector'}).click();
        await page.getByRole('tab', {name: 'Assistant'}).click();
        await expect(page.getByRole('region', {name: 'Suggestions'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'assistant-review', backend: 'assistants-review', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector'}).click();
        await page.getByRole('tab', {name: 'Assistant'}).click();
        await page.getByRole('button', {name: 'Review', exact: true}).click();
        await expect(page.getByRole('region', {name: 'Review'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // A low window: the sheets scroll inside and their buttons stay in view.
    {name: 'ai-sheet-low', backend: 'ai-failing', folder: true, viewport: {width: 1100, height: 700}, open: page => testedSheet(page, /^The test failed/)},
    {name: 'ai-consent-low', backend: 'ai-consent', folder: true, viewport: {width: 1100, height: 700}, open: async page => {
        await providerList(page);
        await page.getByRole('button', {name: 'Review: OpenAI'}).click();
        await expect(page.getByRole('button', {name: 'Cancel'})).toBeFocused();
        await page.mouse.move(0, 0);
    }},
    // A run with a provider: what it sends and costs, and the line while it sends.
    {name: 'run-sheet', backend: 'run', folder: true, open: runSheet},
    {name: 'run-sheet-low', backend: 'run-low', folder: true, open: runSheet},
    {name: 'run-sheet-unpriced', backend: 'run-unpriced', folder: true, open: runSheet},
    {name: 'run-sending', backend: 'run-sending', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector', exact: true}).click();
        await page.getByRole('tab', {name: 'Activity'}).click();
        await expect(page.getByRole('list', {name: 'Running'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'guide', folder: true, open: press('Guide')},
    {name: 'guide-search', folder: true, open: async page => {
        await press('Guide')(page);
        await page.getByRole('searchbox', {name: 'Search the guide'}).fill('sharp');
        await expect(page.getByRole('list', {name: 'Pages found'})).toBeVisible();
    }},
    // The smallest window.
    {name: 'guide-low', folder: true, viewport: {width: 1100, height: 700}, open: press('Guide')},
    // Over a sheet, at its page: settings are named and can't be opened from here.
    {name: 'guide-over-sheet', folder: true, open: async page => {
        await press('Export (2)')(page);
        await page.keyboard.press('F1');
        await expect(page.getByRole('heading', {name: 'Export photos'})).toBeFocused();
    }},
    // What AI has used: in the status line, in its panel and in Settings.
    {name: 'ai-usage', backend: 'ai-usage', folder: true, open: async page => {
        await page.getByRole('button', {name: /^AI this month/}).click();
        await expect(page.getByRole('dialog')).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'ai-usage-calm', backend: 'ai-usage-calm', folder: true, open: async page => {
        await expect(page.getByRole('button', {name: /^AI this month.*of/})).toBeVisible();
    }},
    {name: 'ai-usage-out', backend: 'ai-usage-out', folder: true, open: async page => {
        await expect(page.getByRole('button', {name: /Budget used up/})).toBeVisible();
    }},
    {name: 'ai-usage-narrow', backend: 'ai-usage', folder: true, viewport: {width: 1000, height: 700}, open: async page => {
        await expect(page.getByRole('button', {name: /^AI this month/})).toBeVisible();
    }},
    {name: 'ai-usage-settings', backend: 'ai-usage', folder: true, open: async page => {
        await searchSettings(page, 'tokens');
        await expect(page.getByRole('table', {name: 'By source'})).toBeVisible();
    }},
    // The person's own instructions, and the whole prompt they are part of.
    {name: 'ai-instructions', backend: 'ai-instructions', folder: true, open: async page => {
        await searchSettings(page, 'prompt');
        await expect(page.getByText(/tokens per photo/)).toBeVisible();
    }},
    {name: 'ai-prompt', backend: 'ai-prompt', folder: true, open: async page => {
        await searchSettings(page, 'prompt');
        await page.getByRole('button', {name: 'Show the full prompt'}).click();
        await expect(page.getByRole('tab', {name: 'Describe'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'commands', folder: true, open: async page => {
        await page.keyboard.press('Control+k');
        await expect(page.getByRole('option', {name: /^Pick ?P$/})).toBeVisible();
    }},
    {name: 'shortcuts', folder: true, open: async page => {
        await page.keyboard.press('?');
        await dialog(page);
    }},
    {name: 'about', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Settings', exact: true}).click();
        await page.getByRole('button', {name: 'About CullSnap'}).click();
        await dialog(page);
    }},
    {name: 'cloud', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Add photos'}).click();
        await page.getByRole('menuitem', {name: 'Cloud albums…'}).click();
        await dialog(page);
    }},
    {name: 'add-device', backend: 'add-device', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Add photos'}).click();
        await page.getByRole('menuitem', {name: 'Device…'}).click();
        await dialog(page);
        await expect(page.getByText('Canon EOS R6')).toBeVisible();
    }},
    {name: 'export', folder: true, open: async page => {
        await press('Export (2)')(page);
        await expect(page.getByText(/214\.0 GB free/)).toBeVisible();
    }},
    {name: 'inspector', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector', exact: true}).click();
        await expect(page.getByRole('region', {name: 'AI opinion'})).toBeVisible();
        await expect(page.getByRole('img', {name: /^Histogram/})).toBeVisible();
    }},
    {name: 'inspector-people', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector', exact: true}).click();
        await page.getByRole('tab', {name: 'People'}).click();
        await expect(page.getByText('Not analyzed')).toBeVisible();
    }},
    {name: 'inspector-faces', backend: 'people', folder: true, open: async page => {
        await page.getByRole('button', {name: 'Inspector', exact: true}).click();
        await page.getByRole('tab', {name: 'People'}).click();
        await expect(page.getByRole('button', {name: 'Show Mira at 100%'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'people', backend: 'people', folder: true, open: async page => {
        await page.getByRole('button', {name: 'All people'}).click();
        await expect(page.getByRole('button', {name: 'Filter by Mira'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'view-grid', folder: true, open: page => page.getByRole('button', {name: /^Grid/}).click()},
    {name: 'no-sidebar', folder: true, open: page => page.getByRole('button', {name: 'Sidebar', exact: true}).click()},
    // The smallest window, and a large screen.
    {name: 'photos-small', folder: true, viewport: {width: 1100, height: 700}},
    {name: 'all-panes-small', folder: true, viewport: {width: 1100, height: 700}, open: page => page.getByRole('button', {name: 'Inspector', exact: true}).click()},
    {name: 'photos-laptop', folder: true, viewport: {width: 1440, height: 900}},
    {name: 'photos-large', folder: true, viewport: {width: 2560, height: 1440}},
    // The filter chips: a menu of them, and filters that hide every photo.
    {name: 'filter-menu', folder: true, viewport: {width: 1440, height: 900}, open: async page => {
        await page.getByRole('button', {name: 'Stars', exact: true}).click();
        await expect(page.getByRole('menu')).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'filter-empty', folder: true, viewport: {width: 1440, height: 900}, open: async page => {
        await page.getByRole('button', {name: 'Stars', exact: true}).click();
        await page.getByRole('menuitemradio', {name: /^5 or more/}).click();
        await expect(page.getByText(/^No photos match/)).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // Running and finished work, in the status line and in Activity.
    {name: 'activity', backend: 'work', folder: true, open: async page => {
        // The export's trouble comes before what runs, until Activity has shown it.
        await page.getByRole('button', {name: 'Export had problems'}).click();
        await expect(page.getByRole('button', {name: 'Stop AI analysis'})).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    // What connected programs ask for, above the work in Activity.
    {name: 'program-requests', backend: 'asked', folder: true, open: async page => {
        await page.getByRole('button', {name: '2 waiting for you', exact: true}).click();
        await expect(page.getByRole('region', {name: 'Waiting for you'})).toBeVisible();
        // The notice of the first one goes, so that the picture does not depend on the time.
        await expect(page.getByText('Nightly sort asks to move 3 rejected photos aside.')).toHaveCount(1, {timeout: 10_000});
        await page.mouse.move(0, 0);
    }},
    {name: 'whats-new', backend: 'whats-new', open: dialog},
    {name: 'imports-move', backend: 'imports-move', open: dialog},
    {name: 'ui-components', components: true},
    {name: 'ui-dialog', components: true, open: press('Open dialog')},
    {name: 'ui-alert', components: true, open: async page => {
        await page.getByRole('button', {name: 'Open question'}).click();
        await expect(page.getByRole('alertdialog')).toBeVisible();
    }},
    {name: 'ui-menu', components: true, open: async page => {
        await page.getByRole('button', {name: 'Open menu'}).click();
        await expect(page.getByRole('menu')).toBeVisible();
    }},
    // Keyboard focus, so that the ring is under test.
    {name: 'ui-tooltip', components: true, open: async page => {
        // Tab from the button before it: a focus set by script opens no tooltip.
        await page.getByRole('button', {name: /Busy/}).last().focus();
        await page.keyboard.press('Tab');
        await expect(page.getByRole('button', {name: 'Settings', exact: true})).toBeFocused();
        // The tooltip's label and its shortcut.
        await expect(page.getByText(/^Settings.+,$/)).toBeVisible();
    }},
    {name: 'ui-dialog-focus', components: true, open: async page => {
        await page.getByRole('button', {name: 'Open dialog'}).focus();
        await page.keyboard.press('Enter');
        const dialog = page.getByRole('dialog');
        await expect(dialog.getByRole('button', {name: 'Close'})).toBeFocused();
        await page.keyboard.press('Tab');
        await page.keyboard.press('Tab');
        await expect(dialog.getByRole('button', {name: 'Export'})).toBeFocused();
    }},
    {name: 'ui-menu-focus', components: true, open: async page => {
        await page.getByRole('button', {name: 'Open menu'}).focus();
        await page.keyboard.press('Enter');
        await expect(page.getByRole('menuitem', {name: /Open folder/})).toBeFocused();
    }},
    {name: 'ui-toasts', components: true, open: async page => {
        await page.getByRole('button', {name: 'Show toasts'}).click();
        await expect(page.getByText('Could not export')).toBeVisible();
        await page.mouse.move(0, 0);
    }},
    {name: 'assistant', assistant: 'assistant'},
    {name: 'assistant-cards', assistant: 'assistant-cards', viewport: {width: 1280, height: 1300}},
    {name: 'assistant-narrow', assistant: 'assistant-narrow', viewport: {width: 1280, height: 1000}},
    {name: 'assistant-own', assistant: 'assistant-own'},
    {name: 'assistant-own-ready', assistant: 'assistant-own-ready'},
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
    if (scene.viewport) await page.setViewportSize(scene.viewport);
    // The export folder is named after the time.
    await page.clock.setFixedTime(new Date('2026-10-04T18:30:00Z'));
    if (scene.assistant) {
        await page.goto(`/gallery.html?scene=${scene.assistant}&theme=${theme}`);
    } else if (scene.components) {
        await page.goto(`/gallery.html?scene=components&theme=${theme}`);
    } else {
        await page.goto(`/gallery.html?scene=${scene.backend ?? 'default'}&theme=${theme}`);
    }
    if (scene.folder) {
        await page.getByRole('button', {name: 'Open Folder'}).click();
        await expect(page.getByRole('button', {name: 'Export (2)'})).toBeVisible();
        // Where the button of the welcome view was, a photo lies now: no hover in the picture.
        await page.mouse.move(0, 0);
    }
    await scene.open?.(page);
    await page.evaluate(() => document.fonts.ready);
    // No photo is still loading.
    await page.waitForFunction(() => [...document.images].every(image => image.complete));
    // No colour is still fading, such as after the change of theme. What loops never ends.
    await page.waitForFunction(() => document.getAnimations().every(
        animation => animation.playState !== 'running' || animation.effect?.getTiming().iterations === Infinity));
    return errors;
}
