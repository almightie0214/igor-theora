import { expect, it } from 'vitest';
import { deleteCustom, parseCustomThemes, saveCustom, serializeCustomThemes, themeCSS } from './custom';
import type { CustomTheme } from './custom';
import type { ThemeRule } from './variables';

const theme: CustomTheme = { id: 'custom-one', name: '내 테마', base: 'light', scheme: 'dark', vars: { '--bg': '#123456', '--mix-soft': '20%' } };

it.each([null, 'null', '{}', '1', '{', '[null,1,{}]'])('rejects malformed saved themes %s', stored => {
  expect(parseCustomThemes(stored, ['light'])).toEqual([]);
});
it.each([
  { id: 1 }, { name: null }, { base: 'missing' }, { scheme: 'auto' },
  { vars: null }, { vars: [] }, { vars: { '--bg': 123 } },
])('keeps valid items and rejects invalid fields %j', invalid => {
  expect(parseCustomThemes(JSON.stringify([{ ...theme, ...invalid }, theme]), ['light'])).toEqual([theme]);
});
it('round trips the saved format, including arbitrary string variable values', () => {
  expect(parseCustomThemes(serializeCustomThemes([theme]), ['light'])).toEqual([theme]);
});
it('inserts, replaces in place and removes by identity without mutating the source', () => {
  const other = { ...theme, id: 'custom-two' }, renamed = { ...theme, name: '수정' };
  const list = [theme, other];
  expect(saveCustom([theme], other)).toEqual(list);
  expect(saveCustom(list, renamed)).toEqual([renamed, other]);
  expect(deleteCustom(list, theme.id)).toEqual([other]);
  expect(deleteCustom(list, 'missing')).toEqual(list);
  expect(list).toEqual([theme, other]);
});
it.each([
  ['  MY Theme!  ', 'my-theme-'], ['', 'theme'], ['123', 'theme-123'],
  ['나의 테마', '나의-테마'], ['_custom', '_custom'], ['-a', 'theme--a'],
])('exports a CSS theme named %s', (name, slug) => {
  const rules: ThemeRule[] = [
    { selector: ':root,[data-palette]', vars: { '--shared': 'ignore' } },
    { selector: ':root,[data-palette=light]', vars: { '--bg': '#ffffff', '--text': '#000000', 'color-scheme': 'light' } },
    { selector: '[data-palette=light]', vars: { '--text': '#111111' } },
    { selector: '[data-palette=dark]', vars: { '--bg': '#000000' } },
  ];
  const css = themeCSS(name, theme, rules);
  expect(css).toBe(`[data-palette=${slug}]{--bg:#123456;--text:#111111;color-scheme:dark;--mix-soft:20%;}`);
  expect(theme.vars).toEqual({ '--bg': '#123456', '--mix-soft': '20%' });
});
