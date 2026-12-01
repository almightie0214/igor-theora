import { expect, it } from 'vitest';
import {
  baseRules, cyclic, declarations, followers, labelMode, linkedKey, mode, normalizeSelector,
  paletteColors, partDefault, ratioAmount, ratioDefaults, ruleMix, sourceRule,
} from './variables';
import type { Scheme, ThemeEdit, ThemeRule, Variables } from './variables';

const edit: ThemeEdit = { base: 'light', scheme: 'light', vars: {} };
const rules: ThemeRule[] = [
  { selector: ':root', vars: { '--bg': '#ffffff', '--text': '#000000', '--root-only': 'value' } },
  { selector: ':root,[data-palette]', vars: { '--mix-soft': '16%', '--bg': '#eeeeee' } },
  { selector: '[data-scheme=dark]', vars: { '--bg': '#111111', '--mix-status-bg': '18%' } },
  { selector: '[data-palette=light]', vars: { '--bg': '#aabbcc' } },
  { selector: '[data-palette=light]', vars: { '--text': '#123456' } },
];

it('merges declaration layers by scheme and base while leaving the inputs intact', () => {
  expect(declarations(rules, 'light', 'dark')).toEqual({
    '--bg': '#aabbcc', '--text': '#123456', '--root-only': 'value', '--mix-soft': '16%', '--mix-status-bg': '18%',
  });
  expect(declarations(rules, 'missing', 'dark')['--bg']).toBe('#111111');
  expect(declarations(rules, 'missing', 'light')['--bg']).toBe('#eeeeee');
  expect(baseRules(rules, 'light')).toEqual({ '--bg': '#aabbcc', '--text': '#123456' });
  expect(baseRules(rules, 'missing')).toEqual({});
  expect(rules[0].vars['--bg']).toBe('#ffffff');
});
it.each([
  [':root, [data-palette="light"]', ':root,[data-palette=light]'],
  ["[data-scheme='dark']", '[data-scheme=dark]'],
])('normalizes CSSOM selector %s', (selector, expected) => {
  expect(normalizeSelector(selector)).toBe(expected);
});
it('collects unique six-digit palette literals in rule order', () => {
  expect(paletteColors([...rules, { selector: ':root', vars: { a: '#ffffff', b: '#fff', c: 'var(--bg)', d: '#ABCDEF' } }]))
    .toEqual(['#ffffff', '#000000', '#eeeeee', '#111111', '#aabbcc', '#123456', '#ABCDEF']);
});
it.each([
  [{ '--a': 'var(--a)' }, {}, true],
  [{ '--a': 'var(--b)', '--b': '#ffffff' }, {}, false],
  [{ '--a': 'var(--b)', '--b': '#ffffff' }, { '--b': 'var(--a)' }, true],
  [{ '--a': 'var(--b)', '--b': 'var(--a)' }, { '--b': '#ffffff' }, false],
  [{ '--a': 'color-mix(in srgb, var( --b), var(--c))', '--b': '#000000', '--c': 'var(--a)' }, {}, true],
  [{ '--a': 'var(--missing)' }, {}, false],
  [{ '--a': 'var(--b)', '--b': 'var(--d)', '--c': 'var(--d)', '--d': '#ffffff' }, {}, false],
] as [Variables, Variables, boolean][])('detects cycles across declarations and edits %j %j', (declared, overrides, expected) => {
  expect(cyclic(declared, overrides)).toBe(expected);
});
it.each(['light', 'dark'] as Scheme[])('uses ratio defaults for %s', scheme => {
  for (const key of Object.keys(ratioDefaults) as (keyof typeof ratioDefaults)[]) {
    const expected = scheme === 'dark' && key === 'line' ? 14 : scheme === 'dark' && key === 'status-bg' ? 18
      : scheme === 'dark' && key === 'status-ink' ? 0 : ratioDefaults[key];
    expect(ratioAmount(key, { ...edit, scheme }, {})).toBe(expected);
    expect(ratioAmount(key, { ...edit, scheme, vars: { ['--mix-' + key]: '0%' } }, {})).toBe(0);
    expect(ratioAmount(key, { ...edit, scheme }, { ['--mix-' + key]: '27%' })).toBe(27);
  }
});
it('prefers edited ratios and falls back from an invalid amount', () => {
  expect(ratioAmount('soft', { ...edit, vars: { '--mix-soft': '23%' } }, { '--mix-soft': '16%' })).toBe(23);
  expect(ratioAmount('soft', { ...edit, vars: { '--mix-soft': 'bad' } }, {})).toBe(16);
});

const declared = {
  '--p-button-bg': 'var(--alias)', '--alias': 'var(--bg)',
  '--bg-hover': 'color-mix(in srgb, var(--text) var(--mix-hover), transparent)',
};
const tokenKeys = ['--bg', '--text', '--bg-hover'];
it.each([
  ['var(--bg)', { source: '--bg', amount: 100, target: 'transparent' }],
  ['var(--alias)', { source: '--bg', amount: 100, target: 'transparent' }],
  ['color-mix(in srgb, var(--text) 25%, transparent)', { source: '--text', amount: 25, target: 'transparent' }],
  ['color-mix(in srgb, var(--text), var(--bg) 30%)', { source: '--text', amount: 70, target: '--bg' }],
  ['color-mix(in srgb, var(--text) var(--mix-hover), transparent)', { source: '--text', amount: 5, target: 'transparent' }],
  ['color-mix(in srgb, var(--text), var(--bg) var(--mix-status-ink))', { source: '--text', amount: 75, target: '--bg' }],
  ['#ffffff', null], ['var(--missing)', null], [undefined, null],
])('describes a derived rule %s', (value, expected) => {
  expect(ruleMix(value, tokenKeys, edit, declared)).toEqual(expected);
});
it('traces source aliases and returns no description for literals', () => {
  expect(sourceRule('--p-button-bg', tokenKeys, edit, declared)).toBe('--bg');
  expect(sourceRule('--bg-hover', tokenKeys, edit, declared)).toEqual({ source: '--text', amount: 5, target: 'transparent' });
  expect(sourceRule('--bg', tokenKeys, edit, { '--bg': '#ffffff' })).toBeNull();
  expect(sourceRule('--p-button-bg', tokenKeys, edit, { '--p-button-bg': 'color-mix(in srgb, var(--bg) 100%, transparent)' }))
    .toEqual({ source: '--bg', amount: 100, target: 'transparent' });
  expect(sourceRule('--a', tokenKeys, edit, { '--a': 'var(--b)', '--b': 'var(--a)' }))
    .toEqual({ source: '--b', amount: 100, target: 'transparent' });
  expect(partDefault('--p-button-bg', declared)).toBe('--alias');
  expect(partDefault('--bg-hover', declared)).toBeUndefined();
});
it.each([
  [{}, 'auto', undefined],
  [{ '--p-button-bg': '#123456' }, 'direct', undefined],
  [{ '--p-button-bg': 'var(--p-card-bg)' }, 'link', '--p-card-bg'],
  [{ '--p-button-bg': 'var(--bg)' }, 'direct', undefined],
] as [Variables, string, string | undefined][])('classifies a part override %j', (vars, expected, link) => {
  expect(mode('--p-button-bg', vars)).toBe(expected);
  expect(linkedKey('--p-button-bg', vars)).toBe(link);
  expect(linkedKey('--bg', { '--bg': 'var(--p-card-bg)' })).toBeUndefined();
});
it.each([[{}, 'auto'], [{ '--ready-label': '#000000' }, 'black'], [{ '--ready-label': '#FFFFFF' }, 'white']] as [Variables, string][])
('classifies badge label overrides %j', (vars, expected) => {
  expect(labelMode('--ready-label', vars)).toBe(expected);
});
it('tracks only automatic shared followers and explicit part links, including transitive mixes', () => {
  const vars = {
    '--p-a-bg': 'var(--bg)', '--p-b-bg': 'var(--p-a-bg)',
    '--p-c-bg': 'color-mix(in srgb, var(--bg) 20%, transparent)', '--p-d-bg': 'var(--p-b-bg)',
  };
  const keys = Object.keys(vars);
  const overrides = { '--p-b-bg': 'var(--p-a-bg)', '--p-c-bg': '#ff0000' };
  expect(followers('--bg', keys, vars, overrides)).toEqual(['--p-a-bg', '--p-d-bg']);
  expect(followers('--p-a-bg', keys, vars, overrides)).toEqual(['--p-b-bg']);
  expect(followers('--p-a-bg', keys, vars, { '--p-a-bg': 'var(--p-b-bg)', '--p-b-bg': 'var(--p-a-bg)' }))
    .toEqual(['--p-b-bg']);
  expect(followers('--missing', keys, vars, {})).toEqual([]);
});
