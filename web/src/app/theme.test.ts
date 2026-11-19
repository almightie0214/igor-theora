import { afterEach, expect, it } from 'vitest';
import { applyTheme, builtInThemes, customThemes, startTheme } from './theme';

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
