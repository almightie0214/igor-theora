import { expect, it } from 'vitest';

const sourceFiles = import.meta.glob<string>('./**/*.{ts,tsx}', {
  query: '?raw',
  eager: true,
  import: 'default',
});
const tableFiles = import.meta.glob<Record<string, string>>('../../core/lang/*/*.json', {
  eager: true,
  import: 'default',
});

const callPattern = /\bt\s*\(\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*")/g;
const simpleEscapes: Record<string, string> = {
  n: '\n',
  r: '\r',
  t: '\t',
  b: '\b',
  f: '\f',
  '\\': '\\',
  '\'': '\'',
  '"': '"',
};

function unquoteLiteral(literal: string): string | null {
  const body = literal.slice(1, -1);
  let out = '';
  for (let i = 0; i < body.length; i++) {
    const ch = body[i];
    if (ch !== '\\') {
      out += ch;
      continue;
    }
    i++;
    if (i >= body.length) return null;
    const next = body[i];
    if (next === 'u') {
      const hex = body.slice(i + 1, i + 5);
      if (!/^[0-9a-fA-F]{4}$/.test(hex)) return null;
      out += String.fromCharCode(Number.parseInt(hex, 16));
      i += 4;
      continue;
    }
    out += simpleEscapes[next] ?? next;
  }
  return out;
}

function collectScriptIDs(text: string, ids: Set<string>) {
  callPattern.lastIndex = 0;
  for (const match of text.matchAll(callPattern)) {
    const id = unquoteLiteral(match[1]);
    if (id !== null) ids.add(id);
  }
}

function collectWebLanguageIDs(files: Record<string, string>): Set<string> {
  const ids = new Set<string>();
  for (const [path, source] of Object.entries(files)) {
    if (path === './lang-ids.test.ts') continue;
    collectScriptIDs(source, ids);
  }
  return ids;
}

function loadLocaleTables(files: Record<string, Record<string, string>>): Record<string, Record<string, string>> {
  const tables: Record<string, Record<string, string>> = {};
  for (const [path, area] of Object.entries(files)) {
    const match = /^\.\.\/\.\.\/core\/lang\/([^/]+)\/[^/]+\.json$/.exec(path);
    if (!match || match[1] === 'ko') continue;
    tables[match[1]] = Object.assign(tables[match[1]] ?? {}, area);
  }
  return tables;
}

function missingLanguageIDs(ids: Iterable<string>, table: Record<string, string>): string[] {
  const missing: string[] = [];
  for (const id of ids) {
    if (!table[id]) missing.push(id);
  }
  return missing.sort();
}

function placeholderSlots(text: string): string[] {
  return (text.match(/\{[0-9]+\}/g) ?? []).sort();
}

it('has every web t() literal id translated with matching placeholders across all non-ko locales', () => {
  const ids = collectWebLanguageIDs(sourceFiles);
  expect(ids.size).toBeGreaterThan(0);
  const tables = loadLocaleTables(tableFiles);
  const locales = Object.keys(tables).sort();
  expect(locales.length).toBeGreaterThanOrEqual(4);
  expect(locales).toEqual(expect.arrayContaining(['en', 'ja', 'zh-Hans', 'zh-Hant']));

  const failures: string[] = [];
  for (const locale of locales) {
    const table = tables[locale];
    for (const id of missingLanguageIDs(ids, table)) {
      failures.push(`${locale} missing ${JSON.stringify(id)}`);
    }
    for (const id of ids) {
      const text = table[id];
      if (!text) continue;
      if (placeholderSlots(id).join(',') !== placeholderSlots(text).join(',')) {
        failures.push(`${locale} ${JSON.stringify(id)}: placeholder mismatch in ${JSON.stringify(text)}`);
      }
    }
  }
  expect(failures).toEqual([]);
});

it('collects single-quoted, multiline and double-quoted web t() calls and reports missing ids', () => {
  const fixture = {
    './known.tsx': `export const label = <p>{t ('언어')}</p>;`,
    './labels.ts': `export const label = t('web fixture: missing TS');`,
    './screens/sample/route.tsx': `export const label = <p>{t(\n'web fixture: missing TSX'\n)}</p>;`,
    './escaped.ts': `export const label = t("web fixture: \\"quoted\\"");`,
    './node_modules/included.ts': `t('web fixture: no exclusions');`,
  };
  const ids = collectWebLanguageIDs(fixture);
  expect(ids.has('언어')).toBe(true);
  const want = [
    'web fixture: "quoted"',
    'web fixture: missing TS',
    'web fixture: missing TSX',
    'web fixture: no exclusions',
  ];
  const tables = loadLocaleTables(tableFiles);
  expect(Object.keys(tables).length).toBeGreaterThanOrEqual(4);
  for (const [locale, table] of Object.entries(tables)) {
    expect(missingLanguageIDs(ids, table), `${locale} missing ids`).toEqual(want);
  }
});
