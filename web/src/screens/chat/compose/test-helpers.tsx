import { render } from '@testing-library/react';
import { applyLanguage } from '../../../app/language';
import { Activity } from 'react';
import type { ReactNode } from 'react';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import type { Fetch } from '../../../data';
import { ReloadBoundary, useReload } from '../../../header/ReloadBoundary';
import { SmallLabelButton } from '../../../parts/controls';
import { ChatPane } from '../ChatPane';
import type { ChatPaneProps } from '../ChatPane';
import type { ComposeStorage, Draft } from './storage';
import { ComposeStorageContext } from './storage';
import { ComposeProvider } from './ComposeProvider';

export class MemoryStorage implements ComposeStorage {
  values = new Map<string, Draft>();
  fail = false;
  async load(key: string) { return this.values.get(key); }
  async save(key: string, value: Draft) {
    if (this.fail) throw new Error('disk full');
    this.values.set(key, structuredClone(value));
  }
}
function ReloadButton() {
  const reload = useReload();
  return <SmallLabelButton onPress={() => { void reload.leave(); }}>Reload</SmallLabelButton>;
}
export function composeFixture(fetcher?: Fetch, storage = new MemoryStorage()) {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  const calls: { path: string; body?: Record<string, unknown> }[] = [];
  const api = new ApiClient(async (path, init) => {
    calls.push({ path, body: init.body ? JSON.parse(String(init.body)) : undefined });
    if (path.startsWith('/design/read')) return Response.json({});
    if (fetcher) return fetcher(path, init);
    return Response.json({ roles: { reviewer: [{ provider: 'codex', model: 'model', effort: 'high' }] }, models: { codex: [{ id: 'model' }] } });
  });
  const store = new ConsoleStore(api);
  store.base({ sources: [{ project: 'B', after: 0, current: true, snapshot: { providers: [{ id: 'codex', name: 'OpenAI', connected: true }] } }] });
  store.setVisible(true);
  let reloaded = 0;
  function Wrapper({ children }: { children: ReactNode }) {
    return <ConsoleDataProvider store={store}><ReloadBoundary reload={() => { reloaded++; }}>
      <ComposeStorageContext value={storage}><ComposeProvider>{children}<ReloadButton /></ComposeProvider></ComposeStorageContext>
    </ReloadBoundary></ConsoleDataProvider>;
  }
  const props: ChatPaneProps = { target: { kind: 'chat', project: 'B', chat: 7 }, active: true, attention: false,
    detail: { phase: 'ready', fresh: true, data: { chat: { id: 7, project: 'B', title: 'Room' }, turns: [], drafts: [] } } };
  const mount = (overrides: Partial<ChatPaneProps> = {}) => {
    const view = (extra: Partial<ChatPaneProps> = {}, hidden = false) => <Activity mode={hidden ? 'hidden' : 'visible'}><ChatPane {...props} {...overrides} {...extra} /></Activity>;
    const mounted = render(view(), { wrapper: Wrapper });
    return { ...mounted, update: (extra: Partial<ChatPaneProps>) => mounted.rerender(view(extra)), hide: (hidden: boolean) => mounted.rerender(view({}, hidden)) };
  };
  return { api, store, calls, storage, props, mount, Wrapper, writes: () => calls.filter(call => call.body && !call.path.startsWith('/design/read')), reloaded: () => reloaded };
}
export function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}
