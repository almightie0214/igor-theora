import { useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { SettingsController } from '../settings/SettingsController';
import { SettingsContext } from '../settings/contract';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import { applyLanguage } from '../../app/language';
import section from './settings';
import '../../styles/tokens.css';
import '../../styles/base.css';
import '../settings/settings.css';

type Account = { key: string; rank: number; provider: string; name: string; kind: string; connected: boolean };
type Write = { path: string; body: unknown };

const account = (key: string, rank: number, provider = 'codex'): Account => ({ key, rank, provider, name: key, kind: 'oauth', connected: true });

function Fixture({ controller }: { controller: SettingsController }) {
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
  return <SettingsContext value={{ controller, snapshot }}><ReloadBoundary><section.Component /></ReloadBoundary></SettingsContext>;
}

/** Real accounts settings section over an in-page server; the browser test reads window.accountFixture. */
export async function mountAccountsFixture() {
  document.documentElement.dataset.scheme = 'light';
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  let data = { revision: 'r0', credits: { one: true }, accounts: [account('one', 1), account('two', 2), account('other', 1, 'claude')] };
  const requests: Write[] = [];
  const api = new ApiClient(async (path, init) => {
    if (path === '/api/quotas') {
      return Response.json(data.accounts.map(a => ({ ...a, windows: [{ label: '5h', used_percent: 50, resets_at: '2099-01-01T00:00:00Z' }] })));
    }
    if (init.method !== 'POST') return Response.json(data);
    const body = JSON.parse(String(init.body));
    requests.push({ path, body });
    if (path === '/provider/order') {
      data = { ...data, accounts: (body.accounts as string[]).map((key, i) => account(key, i + 1)).concat(account('other', 1, 'claude')) };
    }
    return Response.json({});
  });
  const controller = new SettingsController(api);
  await controller.refresh();
  const store = new ConsoleStore(api);
  store.base({ sources: [{ project: 'A', current: true, after: 0, snapshot: {
    providers: [{ id: 'codex', name: 'Codex', login: true, key: true }, { id: 'claude', name: 'Claude', login: true, key: true }],
  } }] });
  store.setVisible(true);
  Object.assign(window, { accountFixture: { requests, refresh: () => controller.refresh(true) } });
  createRoot(document.getElementById('root')!).render(<ConsoleDataProvider store={store}>
    <TablePreferencesProvider preferences={new TablePreferences()}><Fixture controller={controller} /></TablePreferencesProvider>
  </ConsoleDataProvider>);
}
