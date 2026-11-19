import { useSyncExternalStore } from 'react';
import { act, render } from '@testing-library/react';
import { ConsoleDataProvider, ConsoleStore, ApiClient } from '../../data';
import { base, deferred } from '../../data/test-helpers';
import { SettingsController } from '../settings/SettingsController';
import { SettingsContext } from '../settings/contract';
import { language } from '../settings/test-helpers';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import section from './settings';
import { applyModels, applyRole } from './model';
import type { Catalog, Entry, RoleSettings } from './model';
import type { RoleAccount } from './RoleAccounts';

export const entry = (model = 'sol', effort = 'high', provider: Entry['provider'] = 'codex'): Entry => ({ provider, model, effort, service_tier: '' });
export function initial(): RoleSettings {
  return { revision: 'r0', roles: { implementer: [entry()], reviewer: [entry('retired')], retro: [], checker: [], librarian: [] },
    roles_inherited: {}, models_shown: ['codex:sol', 'codex:unknown', 'claudecode:manual'],
    models: { codex: [{ id: 'sol', context_tokens: 100, reasoning_efforts: ['low', 'medium', 'high', 'xhigh', 'max'], service_tiers: [{ id: 'priority', name: 'Fast' }] },
      { id: 'unknown', context_tokens: 300 }], claudecode: [{ id: 'manual', context_tokens: 200 }] },
    accounts: [{ provider: 'codex', connected: true }] };
}
export function catalog(): Catalog {
  return { codex: [{ id: 'sol', listed: true, provider_tokens: 100, reasoning_efforts: ['low', 'medium', 'high', 'xhigh', 'max'], service_tiers: [{ id: 'priority', name: 'Fast' }] },
    { id: 'retired', listed: false }, { id: 'unknown', context_tokens: 1000000 }, { id: 'extra', provider_tokens: 200, reasoning_efforts: ['low', 'high'] }],
    claudecode: [{ id: 'manual', listed: false }], status: { codex: { ok: true }, claudecode: { ok: true } } };
}
export async function fixture(data = initial()) {
  const state = { data, live: catalog(), status: 200, post: null as Promise<Response> | null, read: null as Promise<Response> | null,
    settingsRead: null as Promise<Response> | null, quotas: data.accounts as readonly RoleAccount[], quotaRead: null as Promise<Response> | null,
    measure: { context_tokens: 4096, reasoning_efforts: ['low', 'high'] } as Record<string, unknown>, measurePost: null as Promise<Response> | null,
    measureSignal: null as AbortSignal | null };
  const calls: { path: string; method: string; body: Record<string, unknown> }[] = [], started = deferred<void>();
  const api = new ApiClient(async (path, init) => {
    const method = init.method ?? 'GET', body = init.body ? JSON.parse(String(init.body)) as Record<string, unknown> : {};
    calls.push({ path, method, body });
    if (path === '/api/settings/models') return state.read ?? Response.json(state.live);
    if (path === '/api/quotas') return state.quotaRead ?? Response.json(state.quotas);
    if (method === 'GET') return state.settingsRead ?? Response.json(state.data);
    if (path === '/settings/models/measure') { state.measureSignal = init.signal as AbortSignal; return state.measurePost ?? Response.json(state.measure); }
    started.resolve();
    if (state.post) return state.post;
    if (state.status !== 200) return Response.json({ error: 'roles.implementer[0]: refused' }, { status: state.status });
    return write(state, path, body);
  });
  const controller = new SettingsController(api); await controller.refresh();
  return { controller, state, calls, started, posts: () => calls.filter(call => call.method === 'POST'), deferred };
}
function write(state: { data: RoleSettings }, path: string, body: Record<string, unknown>) {
  if (path === '/settings/roles') {
    if (JSON.stringify(body.before) !== JSON.stringify(state.data.roles?.[body.role as string] ?? [])) return Response.json({ error: 'external conflict' }, { status: 409 });
    state.data = applyRole(state.data, body);
  }
  if (path === '/settings/models') {
    if (body.revision !== state.data.revision) return Response.json({ error: 'external conflict' }, { status: 409 });
    state.data = applyModels(state.data, body);
  }
  const before = state.data.revision; state.data.revision += 'x';
  return Response.json({ previous_revision: before, revision: state.data.revision, snapshot_revision: state.data.revision,
    roles: state.data.roles, roles_inherited: state.data.roles_inherited });
}
export async function mount(data = initial(), prepare?: (f: Awaited<ReturnType<typeof fixture>>) => void) {
  language(); const f = await fixture(data); prepare?.(f);
  const store = new ConsoleStore(f.controller.api), seed = base('A');
  seed.sources[0].snapshot = { ...seed.sources[0].snapshot, providers: [
    { id: 'codex', name: 'Codex', connected: true }, { id: 'claudecode', name: 'Claude Code CLI', connected: true, cli: true },
    { id: 'agy', name: 'Antigravity CLI', connected: false, cli: true },
  ] }; store.base(seed); store.setVisible(true);
  function Host() {
    const snapshot = useSyncExternalStore(f.controller.subscribe, f.controller.getSnapshot);
    return <SettingsContext value={{ controller: f.controller, snapshot }}><section.Component /></SettingsContext>;
  }
  const view = await act(async () => render(<ConsoleDataProvider store={store}><TablePreferencesProvider preferences={new TablePreferences()}><Host /></TablePreferencesProvider></ConsoleDataProvider>));
  return { ...f, store, ...view };
}
