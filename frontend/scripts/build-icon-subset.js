import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { globSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const sourceFont = 'public/fonts/material-symbols.woff2';
const coreFont = 'public/fonts/material-symbols-core-filled.woff2';
const coreInventory = 'src/utils/icon-inventory-core.json';
const fullInventory = 'src/utils/icon-inventory-full.json';
const references = ['src/css/fonts.css', 'public/index.html'];
const read = (file) => readFileSync(path.join(root, file));
const fontHash = () => createHash('sha256').update(read(coreFont)).digest('hex').slice(0, 12);

// Include literal values from templates and code. The bundled font inventory
// filters out unrelated values while covering names supplied through toolbar
// definitions, computed properties, settings objects and component props.
function collectIcons(available) {
  const supported = new Set(available);
  const icons = new Set();
  const unknown = new Set();
  for (const file of globSync('src/**/*.{js,ts,vue}', { cwd: root })) {
    if (file.includes('/i18n/') || /\.(test|spec)\./.test(file) || file === 'src/utils/material-symbols.js') continue;
    const source = read(file).toString();
    for (const [, name] of source.matchAll(/["'`]([a-z][a-z0-9_]*)["'`]/g)) {
      if (supported.has(name)) icons.add(name);
    }
    const explicitIcons = [
      /material-symbols(?:-outlined)?[^>]*>\s*([a-z][a-z0-9_]*)\s*</g,
      /(?:\b(?:icon|materialSymbol)\s*:\s*|(?<!:)\bicon=)["']([a-z][a-z0-9_]*)["']/g,
    ];
    for (const pattern of explicitIcons) {
      for (const [, name] of source.matchAll(pattern)) {
        if (supported.has(name)) icons.add(name);
        else if (name !== 'close_back') unknown.add(`${file}: ${name}`);
      }
    }
  }
  if (unknown.size) throw new Error(`Unsupported Material Symbols:\n${[...unknown].join('\n')}`);
  return [...icons].sort();
}

function runSubsetter(args, input) {
  const result = spawnSync(process.env.PYTHON || 'python3', ['scripts/subset-material-symbols.py', sourceFont, ...args], {
    cwd: root,
    encoding: 'utf8',
    input,
  });
  if (result.error || result.status !== 0) {
    throw new Error(`Icon sync needs Python with fonttools[woff].\n${result.error || result.stderr}`);
  }
  return result.stdout;
}

function updateReferences(hash) {
  for (const file of references) {
    const text = read(file).toString();
    const updated = text.replace(/material-symbols-core-filled\.woff2(?:\?v=[a-f0-9]+)?/g, `material-symbols-core-filled.woff2?v=${hash}`);
    writeFileSync(path.join(root, file), updated);
  }
}

function main() {
  if (process.argv.includes('--check') || process.argv.includes('-c')) {
    const inventory = JSON.parse(read(fullInventory));
    const icons = collectIcons(inventory.names);
    const sourceHash = createHash('sha256').update(read(sourceFont)).digest('hex');
    if (inventory.sha256 !== sourceHash
      || JSON.stringify(icons) !== JSON.stringify(JSON.parse(read(coreInventory)))
      || references.some((file) => !read(file).includes(`material-symbols-core-filled.woff2?v=${fontHash()}`))) {
      throw new Error('Material Symbols font or inventory is out of date. Run: npm run icons:sync');
    }
    console.log(`Verified Material Symbols inventory and font fingerprint (${icons.length} startup icons).`);
    return;
  }
  const names = JSON.parse(runSubsetter([]));
  const icons = collectIcons(names);
  runSubsetter([coreFont], JSON.stringify(icons));
  const sha256 = createHash('sha256').update(read(sourceFont)).digest('hex');
  writeFileSync(path.join(root, fullInventory), JSON.stringify({ sha256, names }) + '\n');
  writeFileSync(path.join(root, coreInventory), JSON.stringify(icons, null, 2) + '\n');
  updateReferences(fontHash());
  console.log(`Generated ${icons.length} startup icons from the bundled font.`);
}

try {
  main();
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
