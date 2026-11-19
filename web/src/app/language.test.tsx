import { render, screen, within } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { RoutedApp } from './RoutedApp';
import { ConsoleDataProvider, ConsoleStore } from '../data';
import { applyLanguage, langCode, languages, t } from './language';

const defaultLanguage = { langCode, languages, t };
function LocalizedScreen() {
  return <main><h1>{t('로컬 콘솔')}</h1><p>{t('연결 · {0} {1}', 2, 5)}</p></main>;
}
afterEach(() => { applyLanguage(defaultLanguage); window.history.replaceState(null, '', '/'); });

it('renders the runtime translation module and applies document metadata, forwarding arguments', () => {
  const languageList = [{ code: 'ja', name: '日本語' }];
  applyLanguage({
    langCode: 'ja', languages: languageList,
    t(id, ...args) {
      if (id === '로컬 콘솔') return 'ローカルコンソール';
      if (id === '연결 · {0} {1}') return args.join(', ');
      return id;
    },
  });
  window.history.replaceState(null, '', '/language-fixture');
  render(<ConsoleDataProvider store={new ConsoleStore()}>
    <RoutedApp routes={[{ name: 'language-fixture', paths: ['/language-fixture'], Screen: LocalizedScreen }]} />
  </ConsoleDataProvider>);
  expect(within(screen.getByRole('main')).getByRole('heading', { name: 'ローカルコンソール' })).toBeTruthy();
  expect(document.documentElement.lang).toBe('ja');
  expect(document.title).toBe('Theora · ローカルコンソール');
  expect(langCode).toBe('ja');
  expect(languages).toEqual(languageList);
  expect(screen.getByText('2, 5')).toBeTruthy();
});
