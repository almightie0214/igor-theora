import { afterEach, expect, it } from 'vitest';
import { applyTheme, applyThemeValue, builtInThemes, customThemes, startTheme, themeVariables } from './theme';

const root = document.documentElement;
afterEach(() => { localStorage.clear(); applyTheme('light'); });

it.each(builtInThemes)('restores the saved built-in $id', ({ id, scheme }) => {
  localStorage.setItem('theme', id);
  startTheme();
  expect(root.dataset).toMatchObject({ theme: id, scheme });
});
it('falls back to light for an unknown theme', () => {
  applyTheme('missing');
  expect(root.dataset).toMatchObject({ theme: 'light', scheme: 'light' });
});
it('restores custom theme identity and switches back to a built-in theme', () => {
  localStorage.setItem('customThemes', JSON.stringify([{
    id: 'custom-example', name: 'Example', base: 'apricot', scheme: 'dark', vars: { '--bg': '#333333' },
  }]));
  localStorage.setItem('theme', 'custom-example');
  startTheme();
  expect(root.dataset).toMatchObject({ theme: 'apricot', scheme: 'dark' });
  expect(customThemes().map(theme => theme.id)).toEqual(['custom-example']);
  applyTheme('light');
  expect(root.dataset).toMatchObject({ theme: 'light', scheme: 'light' });
});
it.each([
  [{ '--accent': '#123456' }, { '--accent': '#123456' }],
  [{ '--accent': 'color-mix(in srgb, var(--text) 20%, transparent)' }, { '--accent': 'color-mix(in srgb, var(--text) 20%, transparent)' }],
  [{ '--accent': 'url(x)' }, {}],
  [{ '--accent': 'var(--text);background:url(x)' }, {}],
  [{ color: 'red' }, {}],
] as [Record<string, string>, Record<string, string>][])('accepts the same transient variables a saved theme accepts %j', (vars, expected) => {
  expect(themeVariables(vars)).toEqual(expected);
});
it('applies transient values and clears them on the next built-in theme', () => {
  applyThemeValue({ base: 'dark', scheme: 'dark', vars: { '--accent': '#123456', '--p-card-bg': 'url(x)' } });
  expect(root.dataset).toMatchObject({ theme: 'dark', scheme: 'dark' });
  expect(root.style.getPropertyValue('--accent')).toBe('#123456');
  expect(root.style.getPropertyValue('--p-card-bg')).toBe('');
  applyTheme('light');
  expect(root.dataset).toMatchObject({ theme: 'light', scheme: 'light' });
  expect(root.style.getPropertyValue('--accent')).toBe('');
});
it('falls back when stored custom themes are malformed', () => {
  localStorage.setItem('customThemes', '{');
  localStorage.setItem('theme', 'bad');
  startTheme();
  expect(root.dataset.theme).toBe('light');
});
it('falls back when storage access fails', () => {
  const descriptor = Object.getOwnPropertyDescriptor(window, 'localStorage')!;
  Object.defineProperty(window, 'localStorage', { configurable: true, get() { throw new Error('denied'); } });
  try {
    expect(customThemes()).toEqual([]);
    startTheme();
    expect(root.dataset.theme).toBe('light');
  } finally { Object.defineProperty(window, 'localStorage', descriptor); }
});
