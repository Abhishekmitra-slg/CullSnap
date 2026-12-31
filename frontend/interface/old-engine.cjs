// Starts the built app in the WebKit that macOS 12 came with, and fails on any
// script error. Runs in an old Playwright image with Node 14, without network:
//   node old-engine.cjs <folder of playwright-core> <dist> <dist-gallery>
'use strict';
const fs = require('fs');
const http = require('http');
const path = require('path');

const [core, app, gallery] = process.argv.slice(2);
const {webkit} = require(path.resolve(core));
const types = {'.css': 'text/css', '.html': 'text/html', '.js': 'text/javascript', '.woff2': 'font/woff2'};

function serve(root) {
    const server = http.createServer((request, response) => {
        const name = path.join(root, path.normalize(request.url.split('?')[0]));
        if (!fs.existsSync(name) || fs.statSync(name).isDirectory()) {
            response.writeHead(404);
            response.end();
            return;
        }
        response.writeHead(200, {'Content-Type': types[path.extname(name)] || 'application/octet-stream'});
        response.end(fs.readFileSync(name));
    });
    return new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(server)));
}

// The app's own build has no stand-in backend, so a silent one is put in.
function silentBackend() {
    window.go = {app: {App: new Proxy({}, {get: () => () => Promise.resolve(null)})}};
    window.runtime = new Proxy({}, {
        get: (_, name) => (String(name).startsWith('EventsOn') ? () => () => {} : () => Promise.resolve(null)),
    });
}

async function check(browser, name, root, page_, prepare, use, ready = 'text=Open Folder') {
    const server = await serve(root);
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    try {
        if (prepare) await page.addInitScript(prepare);
        await page.goto(`http://127.0.0.1:${server.address().port}/${page_}`);
        await page.waitForSelector(ready, {timeout: 10000});
        if (use) await use(page);
    } catch (error) {
        errors.push(error.message);
    } finally {
        await page.close();
        server.close();
    }
    console.log(`${errors.length ? 'FAIL' : 'ok  '} WebKit ${browser.version()}: ${name}`);
    errors.forEach(error => console.log(`     ${error}`));
    return errors.length === 0;
}

(async () => {
    const browser = await webkit.launch();
    const started = await check(browser, 'the app starts', app, 'index.html', silentBackend);
    const opened = await check(browser, 'a folder opens', gallery, 'gallery.html?scene=default', null, async page => {
        await page.click('text=Open Folder');
        await page.waitForSelector('text=Export (2)', {timeout: 10000});
        // A divider: the pointer and the keys.
        const divider = '[role=separator][aria-label="Grid width"]';
        const width = () => page.getAttribute(divider, 'aria-valuenow').then(Number);
        const before = await width();
        const box = await (await page.$(divider)).boundingBox();
        await page.mouse.move(box.x + 2, box.y + 100);
        await page.mouse.down();
        await page.mouse.move(box.x + 62, box.y + 100, {steps: 3});
        await page.mouse.up();
        await page.press(divider, 'ArrowRight');
        const after = await width();
        if (after !== before + 76) throw new Error(`the divider moved from ${before} to ${after}`);
        await page.click('text=Settings');
        await page.waitForSelector('[aria-label="Settings"][data-takes-keys]', {timeout: 10000});
    });
    const worked = await check(browser, 'the base components work', gallery, 'gallery.html?scene=components', null, async page => {
        const shown = selector => page.waitForSelector(selector, {timeout: 5000});
        const gone = selector => page.waitForSelector(selector, {state: 'detached', timeout: 5000});
        await page.click('text=Open dialog');
        await shown('[role=dialog][aria-modal=true]');
        await page.keyboard.press('Escape');
        await gone('[role=dialog][aria-modal=true]');
        await page.click('text=Open menu');
        await shown('[role=menu]');
        await page.keyboard.press('Escape');
        await gone('[role=menu]');
        await page.click('text=Open question');
        await shown('[role=alertdialog]');
        await page.click('text=Cancel');
        await gone('[role=alertdialog]');
        await page.click('text=Show toasts');
        await shown('text=Could not export');
        await page.hover('[aria-label=Settings]');
        await shown('text=Settings');
    }, 'text=Open dialog');
    await browser.close();
    process.exit(started && opened && worked ? 0 : 1);
})().catch(error => {
    console.error(error);
    process.exit(1);
});
