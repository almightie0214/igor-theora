import { useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { SettingsController } from '../settings/SettingsController';
import { SettingsContext } from '../settings/contract';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import { applyLanguage } from '../../app/language';
import section from './settings';
import '../../styles/tokens.css';
import '../settings/settings.css';

type Role = { provider: string; model: string; effort: string; service_tier: string };
type Write = { path: string; body: unknown };

const role = (model: string): Role => ({ provider: 'codex', model, effort: 'high', service_tier: '' });
const modelIDs = ['one', 'two', 'three', 'four'];

function Fixture({ controller }: { controller: SettingsController }) {
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
  return <SettingsContext value={{ controller, snapshot }}><section.Component /></SettingsContext>;
}

/** Real roles settings section over an in-page server; the browser test reads window.rolesFixture. */
export async function mountRoleReorderFixture() {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  let data = {
    revision: 'r0',
    roles: { implementer: [role('one'), role('two')], reviewer: [role('three'), role('four')], retro: [], checker: [], librarian: [] } as Record<string, unknown>,
    models: { codex: modelIDs.map(id => ({ id, context_tokens: 100, reasoning_efforts: ['low', 'high'] })) },
    accounts: [],
  };
  const requests: Write[] = [];
  const api = new ApiClient(async (path, init) => {
    if (path === '/api/quotas') return Response.json([]);
    if (path === '/api/settings/models') {
      return Response.json({ codex: modelIDs.map(id => ({ id, listed: true, provider_tokens: 100, reasoning_efforts: ['low', 'high'] })), status: { codex: { ok: true } } });
    }
    if (init.method !== 'POST') return Response.json(data);
    const body = JSON.parse(String(init.body));
    requests.push({ path, body });
    const before = data.revision;
    data = { ...data, revision: before + 'x', roles: { ...data.roles, [body.role]: body.entries } };
    return Response.json({ previous_revision: before, revision: data.revision, snapshot_revision: data.revision, roles: data.roles });
  });
  const controller = new SettingsController(api);
  await controller.refresh();
  const store = new ConsoleStore(api);
  store.base({ sources: [{ project: 'A', current: true, after: 0, snapshot: { providers: [{ id: 'codex', name: 'Codex', connected: true }] } }] });
  store.setVisible(true);
  Object.assign(window, { rolesFixture: { requests, flush: () => controller.flush(), roles: () => data.roles } });
  createRoot(document.getElementById('root')!).render(<ConsoleDataProvider store={store}>
    <TablePreferencesProvider preferences={new TablePreferences()}><Fixture controller={controller} /></TablePreferencesProvider>
  </ConsoleDataProvider>);
}
