import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { useLocale, useTranslator } from '@astryxdesign/core/i18n';
import { useTheme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { ConsoleDataProvider, ConsoleStore } from '../data';
import { deferred } from '../data/test-helpers';
import { astryxLocale, loadAstryxMessages } from './AstryxRoot';
import type { AstryxLocaleLoader, AstryxMessages } from './AstryxRoot';
import { applyLanguage, langCode, languages, t } from './language';
import { RoutedApp } from './RoutedApp';
import { applyTheme } from './theme';

const defaultLanguage = { langCode, languages, t };

function AstryxProbe() {
  const { name, mode } = useTheme();
  const locale = useLocale();
  const translate = useTranslator();
  return (
    <main>
      <h1>Astryx Ready</h1>
      <p data-testid="theme">{name}:{mode}</p>
      <p data-testid="locale">{locale}</p>
      <p data-testid="next">{translate('@astryx.pagination.next')}</p>
    </main>
  );
}

function mountApp(loadAstryxLocale?: AstryxLocaleLoader) {
  const store = new ConsoleStore();
  store.base({ sources: [{ project: 'A', current: true, snapshot: {}, after: 0 }] });
  return render(
    <ConsoleDataProvider store={store}>
      <RoutedApp
        routes={[{ name: 'probe', paths: ['/'], Screen: AstryxProbe }]}
        loadAstryxLocale={loadAstryxLocale}
      />
    </ConsoleDataProvider>,
  );
}

afterEach(() => {
  localStorage.clear();
  applyTheme('light');
  applyLanguage(defaultLanguage);
  window.history.replaceState(null, '', '/');
});

it('maps console language codes to Astryx locales', () => {
  expect(astryxLocale('en')).toBe('en');
  expect(astryxLocale('ja')).toBe('ja-JP');
  expect(astryxLocale('ko')).toBe('ko-KR');
  expect(astryxLocale('zh-Hans')).toBe('zh-CN');
  expect(astryxLocale('zh-Hant')).toBe('zh-TW');
  expect(astryxLocale('unknown')).toBe('en');
});

it('renders inside Astryx neutral Theme and syncs data-theme with built-in dark and custom themes', () => {
  applyLanguage({ langCode: 'en', languages: [{ code: 'en', name: 'English' }], t: id => id });
  applyTheme('light');
  const requested: string[] = [];
  mountApp(async locale => { requested.push(locale); return {}; });

  const wrapper = document.querySelector('[data-astryx-theme="neutral"]');
  expect(wrapper).not.toBeNull();
  expect(wrapper!.contains(screen.getByRole('main'))).toBe(true);
  expect(screen.getByTestId('theme').textContent).toBe(`${neutralTheme.name}:light`);
  expect(document.documentElement.dataset).toMatchObject({ theme: 'light', palette: 'light', scheme: 'light' });
  expect(requested).toEqual([]);

  act(() => applyTheme('dark'));
  expect(screen.getByTestId('theme').textContent).toBe(`${neutralTheme.name}:dark`);
  expect(document.documentElement.dataset).toMatchObject({ theme: 'dark', palette: 'dark', scheme: 'dark' });

  localStorage.setItem('customThemes', JSON.stringify([
    { id: 'custom-night', name: 'Night', base: 'apricot', scheme: 'dark', vars: { '--bg': '#112233' } },
    { id: 'custom-day', name: 'Day', base: 'paper-clay', scheme: 'light', vars: { '--bg': '#fafafa' } },
  ]));
  act(() => applyTheme('custom-night'));
  expect(screen.getByTestId('theme').textContent).toBe(`${neutralTheme.name}:dark`);
  expect(document.documentElement.dataset).toMatchObject({ theme: 'dark', palette: 'apricot', scheme: 'dark' });

  act(() => applyTheme('custom-day'));
  expect(screen.getByTestId('theme').textContent).toBe(`${neutralTheme.name}:light`);
  expect(document.documentElement.dataset).toMatchObject({ theme: 'light', palette: 'paper-clay', scheme: 'light' });
});

it('requests only ja-JP messages for ja language and renders with default English fallback before load', async () => {
  applyLanguage({ langCode: 'ja', languages: [{ code: 'ja', name: '日本語' }], t: id => id });
  const requested: string[] = [];
  const pending = deferred<AstryxMessages>();
  mountApp(locale => {
    requested.push(locale);
    return pending.promise;
  });

  expect(requested).toEqual(['ja-JP']);
  expect(screen.getByTestId('locale').textContent).toBe('ja-JP');
  expect(screen.getByTestId('next').textContent).toBe('Go to next page');

  const catalog = await loadAstryxMessages('ja-JP');
  await act(async () => {
    pending.resolve(catalog);
    await pending.promise;
  });

  await waitFor(() => expect(screen.getByTestId('next').textContent).toBe('次のページへ'));
  expect(requested).toEqual(['ja-JP']);
});

it('keeps rendering with Astryx default English messages when locale loading fails', async () => {
  applyLanguage({ langCode: 'ja', languages: [{ code: 'ja', name: '日本語' }], t: id => id });
  const requested: string[] = [];
  let rejectLoad!: (error: unknown) => void;
  const loadPromise = new Promise<AstryxMessages>((_resolve, reject) => { rejectLoad = reject; });
  mountApp(locale => {
    requested.push(locale);
    return loadPromise;
  });

  expect(requested).toEqual(['ja-JP']);
  await act(async () => {
    rejectLoad(new Error('locale chunk failed'));
    await loadPromise.catch(() => {});
  });

  expect(screen.getByRole('heading', { name: 'Astryx Ready' })).toBeTruthy();
  expect(screen.getByTestId('locale').textContent).toBe('ja-JP');
  expect(screen.getByTestId('next').textContent).toBe('Go to next page');
  expect(requested).toEqual(['ja-JP']);
});
