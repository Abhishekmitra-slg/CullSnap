// Writes src/components/licences.json: the licence texts the About window shows
// for what is built into the window. It is generated, so that a new or updated
// dependency can't be forgotten: licences.test.ts fails until it is run again.
//
//   node scripts/licences.mjs           write the file
//   node scripts/licences.mjs --check   fail if the file is out of date
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';

const root = new URL('../', import.meta.url);
const target = new URL('src/components/licences.json', root);

const read = path => readFileSync(new URL(path, root), 'utf8').replace(/\r\n/g, '\n').trim();
const manifest = path => JSON.parse(read(path));

// Every package the build can take code from. Types are not built in.
function shippedPackages() {
    const found = new Set();
    const waiting = Object.keys(manifest('package.json').dependencies);
    while (waiting.length > 0) {
        const name = waiting.pop();
        if (found.has(name) || name.startsWith('@types/') || name === 'csstype') continue;
        const path = `node_modules/${name}/package.json`;
        if (!existsSync(new URL(path, root))) continue; // an optional peer that is not installed
        found.add(name);
        const { dependencies = {}, peerDependencies = {} } = manifest(path);
        waiting.push(...Object.keys(dependencies), ...Object.keys(peerDependencies));
    }
    return [...found].sort();
}

function entry(name) {
    const folder = `node_modules/${name}/`;
    const { version, license } = manifest(`${folder}package.json`);
    const file = readdirSync(new URL(folder, root)).find(f => /^licen[cs]e/i.test(f));
    if (!file) throw new Error(`${name} has no licence file`);
    return { name, version, license, text: read(folder + file) };
}

const samples = '../internal/xmp/testdata/';
const eyeModels = '../internal/scoring/eyemodels/';
const entries = [
    ...shippedPackages().map(entry),
    {
        name: 'XMP sample files (from go-xmp, used in tests)',
        version: '',
        license: 'Apache-2.0',
        text: `${read(`${samples}NOTICE`)}\n\n${read(`${samples}LICENSE`)}`,
    },
    {
        name: 'MediaPipe Face Mesh V2 and Blendshape V2 (eye check models, by Google)',
        version: '',
        license: 'Apache-2.0',
        text: `${read(`${eyeModels}NOTICE`)}\n\n${read(`${eyeModels}LICENSE`)}`,
    },
];
const written = `${JSON.stringify(entries, null, 2)}\n`;

if (process.argv.includes('--check')) {
    if (!existsSync(target) || readFileSync(target, 'utf8').replace(/\r\n/g, '\n') !== written) {
        console.error('src/components/licences.json is out of date: run node scripts/licences.mjs');
        process.exit(1);
    }
} else {
    writeFileSync(target, written);
}
