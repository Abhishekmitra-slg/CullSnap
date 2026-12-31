import {defineConfig, devices} from '@playwright/test';

// Run through scripts/interface-tests.sh, which fixes the system the pictures are
// taken on. Fonts differ between systems, so pictures taken elsewhere don't match.
export default defineConfig({
    testDir: '.',
    outputDir: '../test-results',
    snapshotPathTemplate: '{testDir}/../screenshots/{arg}{ext}',
    // axe.spec.ts rewrites one file when told to.
    workers: 1,
    forbidOnly: !!process.env.CI,
    reporter: [['list']],
    // The default threshold of 0.2 lets a changed grey pass, and greys are what the
    // design is made of. 0 fails on differences that come and go between runs.
    expect: {toHaveScreenshot: {animations: 'disabled', caret: 'hide', threshold: 0.02}},
    use: {baseURL: 'http://127.0.0.1:4173', viewport: {width: 1280, height: 800}, trace: 'off'},
    projects: [
        {name: 'chromium', use: {...devices['Desktop Chrome'], viewport: {width: 1280, height: 800}}},
        {name: 'webkit', testMatch: ['idle.spec.ts', 'behaviour.spec.ts', 'panes.spec.ts'], use: {...devices['Desktop Safari'], viewport: {width: 1280, height: 800}}},
    ],
    webServer: {
        command: 'npx --no-install vite preview --config vite.gallery.config.ts --host 127.0.0.1 --port 4173 --strictPort',
        cwd: '..',
        url: 'http://127.0.0.1:4173/gallery.html',
    },
});
