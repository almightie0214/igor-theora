import { readFileSync, readdirSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { expect, it } from 'vitest';
import { catalog } from './catalog';
import { language } from './test-helpers';

const root = resolve('src');
// Shared parts and shell stylesheets are the sample's contract here. Other screens' own part tokens
// (chat-files, graph, settings, usage charts) are follow-up: their editing entries need screen tasks.
const shared = ['parts', 'shell', 'styles'].map(dir => resolve(root, dir)).concat(resolve(root, 'screens', 'theme'));

function stylesheets(dir = root): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap(entry => entry.isDirectory()
    ? stylesheets(join(dir, entry.name))
    : entry.name.endsWith('.css') ? [join(dir, entry.name)] : []);
}
// Every declared part default, and the file that owns it.
function declared() {
  const found = new Map<string, string>();
  for (const file of stylesheets()) {
    for (const match of readFileSync(file, 'utf8').matchAll(/(--p-[\w-]+)\s*:/g)) found.set(match[1], file);
  }
  return found;
}
function roles() {
  language();
  const keys = new Set<string>();
  for (const part of catalog().parts) {
    for (const key of Object.values(part.roles)) if (key.startsWith('--p-')) keys.add(key);
  }
  return keys;
}

it('gives every shared part token this app declares a selectable role in the editor', () => {
  const keys = roles();
  const owned = [...declared()].filter(([, file]) => shared.some(dir => file.startsWith(dir)));
  expect(owned.filter(([key]) => !keys.has(key)).map(([key, file]) => `${key} in ${file}`)).toEqual([]);
});
it('declares a default for every part role the editor can select', () => {
  const defaults = declared();
  expect([...roles()].filter(key => !defaults.has(key))).toEqual([]);
});
it.each([
  ['--p-input-bg', 'background', 'src/parts/controls/fields.css'],
  ['--p-input-line', 'border', 'src/parts/controls/fields.css'],
  ['--p-input-focus-line', 'border', 'src/parts/controls/fields.css'],
  ['--p-input-error-line', 'border', 'src/parts/controls/fields.css'],
])('selects %s, which the control stylesheets really read', (key, property, file) => {
  const parts = catalog().parts;
  const part = parts.find(part => Object.values(part.roles).includes(key))!;
  expect(part).toBeTruthy();
  expect(declared().get(key)).toBe(resolve(file));
  expect(readFileSync(resolve(file), 'utf8')).toMatch(new RegExp(`${property}[^;]*var\\(${key}\\)`));
});
it.each([['toast-done', '--p-toast-success-icon'], ['toast-warn', '--p-toast-warning-icon']])(
  'maps the %s sample to the token the toast surface reads', (id, key) => {
    const part = catalog().parts.find(part => part.id === id)!;
    expect(part.roles.icon).toBe(key);
    expect(readFileSync(resolve('src/parts/surfaces/surfaces.css'), 'utf8')).toContain(`var(${key})`);
  });
