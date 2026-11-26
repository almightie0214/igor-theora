import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { applyLanguage } from '../../app/language';
import { CurrentProjectContext } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { base } from '../../data/test-helpers';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { ThemeServices } from './ThemeServices';
import type { ThemeStorage } from './ThemeServices';

export function language() {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
}
export function memoryStorage(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial));
  const storage: ThemeStorage & { data: Map<string, string>; writes: string[] } = {
    data, writes: [],
    getItem: key => data.get(key) ?? null,
    setItem: (key, value) => { storage.writes.push(key); data.set(key, value); },
  };
  return storage;
}
export function mountTheme(children: ReactNode, storage = memoryStorage(), reload = () => {}) {
  language();
  document.documentElement.removeAttribute('style');
  const api = new ApiClient(async () => new Response('{}'));
  const store = new ConsoleStore(api);
  store.base(base('A')); store.setVisible(true);
  const view = render(<ConsoleDataProvider store={store}><CurrentProjectContext value="A">
    <ReloadBoundary reload={reload}><ThemeServices storage={storage}>{children}</ThemeServices></ReloadBoundary>
  </CurrentProjectContext></ConsoleDataProvider>);
  return { storage, store, ...view };
}
export const root = () => document.documentElement;
export const inline = (key: string) => root().style.getPropertyValue(key);
