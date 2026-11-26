import { Activity, useState, useSyncExternalStore } from 'react';
import { act, render } from '@testing-library/react';
import { applyLanguage } from '../../app/language';
import { RoutedApp } from '../../app/RoutedApp';
import { CurrentProjectContext } from '../../app/navigation';
import { SettingsScreen } from '../settings/SettingsScreen';
import { initialSettings } from '../settings/test-helpers';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { base, deferred } from '../../data/test-helpers';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { ToastProvider } from '../../parts/surfaces';
import type { ToastStore } from '../../parts/surfaces';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import { SettingsController } from '../settings/SettingsController';
import { SettingsContext } from '../settings/contract';
import section from './settings';
import type { AccountRow, AccountsData, ProviderInfo, QuotaRow } from './accountsModel';

export const providerRows: ProviderInfo[] = [
  { id: 'codex', name: 'Codex', login: true, key: true, connected: true },
  { id: 'claude', name: 'Claude', login: true, key: true, connected: true },
  { id: 'coral', name: 'Coral', key: true, connected: true },
  { id: 'hive', name: 'Hive', key: true, connected: true },
  { id: 'claudecode', name: 'Claude Code CLI', cli: true, command: 'claude', connected: true },
  { id: 'agy', name: 'Antigravity CLI', cli: true, command: 'agy', connected: false },
];

export const accounts: AccountRow[] = [
  { provider: 'codex', key: 'codex', rank: 1, name: 'Codex user', kind: 'oauth', connected: true,
    account_id: 'codex-id', expires_at: '2031-01-01T00:00:00Z', plan: 'Pro', subscription_until: '2030-01-01T00:00:00Z', state: 'active' },
  { provider: 'codex', key: 'codex-2', rank: 2, name: 'Codex second', kind: 'oauth', connected: true,
    expires_at: '2020-01-01T00:00:00Z', state: 'exhausted', until: '2099-01-01T00:00:00Z' },
  { provider: 'claude', key: 'claude', rank: 1, name: 'Claude first', kind: 'oauth', connected: true,
    plan: 'Max', subscription_until: '2020-01-01T00:00:00Z', state: 'rejected', reason: 'invalid_grant' },
  { provider: 'claude', key: 'claude-2', rank: 2, name: 'Claude second', kind: 'api_key', connected: true, portal: true },
  { provider: 'coral', key: 'coral', rank: 1, name: 'Coral key', kind: 'api_key', connected: true },
];

export const quotas: QuotaRow[] = [
  { provider: 'codex', key: 'codex', tracked: true, plan: 'Pro', credits: '12.34', credit_state: 'usable', observed_at: '2026-01-01T00:00:00Z',
    windows: [{ label: '5h', label_text: '5h', used_percent: 100, resets_at: '2099-02-01T00:00:00Z' },
      { label: '1주', used_percent: 10, resets_at: '2020-01-01T00:00:00Z' }] },
  { provider: 'codex', key: 'codex-2', tracked: true, observed_at: '2026-01-01T00:00:00Z',
    windows: [{ label: '5h', used_percent: 20, resets_at: '2099-02-01T00:00:00Z' }] },
  { provider: 'claude', key: 'claude', tracked: false, credits: 0, credit_state: 'none', observed_at: '', error: 'untracked failure' },
  { provider: 'claude', key: 'claude-2', tracked: true, credits: '', credit_state: 'usable', observed_at: '2026-01-01T00:00:00Z' },
  { provider: 'coral', key: 'coral', tracked: true, credits: '$166.89', credit_state: 'usable', observed_at: '2026-01-01T00:00:00Z' },
];

export const agyProvider: ProviderInfo = { id: 'agy', name: 'Antigravity CLI', cli: true, command: 'agy', connected: true, accounts: true, adding: false };
export const agyAccounts: AccountRow[] = [
  { provider: 'agy', key: 'agy', rank: 1, name: 'first@example.test', connected: true, tracked: true, active: true },
  { provider: 'agy', key: 'agy-2', rank: 2, name: 'second@example.test', connected: true, tracked: true, active: false, state: 'active' },
];
export const agyQuotas: QuotaRow[] = agyAccounts.map((account, index) => ({
  provider: 'agy', key: account.key, tracked: true, observed_at: `2026-01-0${index + 1}T00:00:00Z`,
  windows: ['1주 · Gemini', '5h · Gemini', '1주 · Claude/GPT', '5h · Claude/GPT'].map((label, window) => ({
    label: `raw-${window}`, label_text: label, used_percent: 10 * (window + 1 + index), resets_at: '2099-02-01T00:00:00Z',
  })),
}));

export type FixtureData = AccountsData & { readonly revision: string };

export function initial(): FixtureData {
  return {
    revision: 'r0', accounts, credits: { codex: true },
    login: { seq: 0, active: false }, login_error: null, portal_logins: {},
  };
}

export async function fixture(data = initial()) {
  const calls: { path: string; method: string; body: Record<string, unknown> }[] = [];
  const quotaSignals: (AbortSignal | null | undefined)[] = [];
  const state = {
    data, quotas: quotas as readonly QuotaRow[], quotaStatus: 200,
    settingsRead: null as Promise<Response> | null, profilesRead: null as Promise<Response> | null, quotaRead: null as Promise<Response> | null,
    post: null as Promise<Response> | null, postStatus: 200, postBody: null as unknown,
    opened: [] as string[],
  };
  const started = deferred<void>();
  const settingsReply = (path: string) => {
    const read = path.includes('profiles=1') ? state.profilesRead : null;
    return read ?? state.settingsRead ?? Response.json(state.data);
  };
  const api = new ApiClient(async (path, init) => {
    const method = init.method ?? 'GET', body = init.body ? JSON.parse(String(init.body)) as Record<string, unknown> : {};
    calls.push({ path, method, body });
    if (path === '/api/quotas') {
      quotaSignals.push(init.signal);
      if (state.quotaRead) return state.quotaRead;
      return state.quotaStatus === 200 ? Response.json(state.quotas) : Response.json({ error: 'quota read failed' }, { status: state.quotaStatus });
    }
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/settings/models') return Response.json({});
    if (path === '/api/settings/cache') return Response.json({ rows: [] });
    if (method === 'GET') return settingsReply(path);
    started.resolve();
    if (state.post) return state.post;
    if (state.postStatus !== 200) return Response.json({ error: String(state.postBody ?? 'refused') }, { status: state.postStatus });
    if (path === '/provider/connect') return Response.json({ seq: 7, url: 'https://login.invalid/relogin' });
    return Response.json({});
  });
  const controller = new SettingsController(api);
  await controller.refresh();
  return { controller, state, calls, quotaSignals, started, posts: () => calls.filter(call => call.method === 'POST') };
}

export async function mount(data = initial(), prepare?: (value: Awaited<ReturnType<typeof fixture>>) => void, navigation = false,
  providers: readonly ProviderInfo[] = providerRows, toastStore?: ToastStore) {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }, { code: 'en', name: 'English' }], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  const f = await fixture(data);
  prepare?.(f);
  if (navigation) {
    window.history.replaceState({}, '', '/settings/accounts');
    f.state.data = { ...initialSettings(), ...data, accounts: data.accounts };
  }
  const store = new ConsoleStore(f.controller.api), seed = base('A');
  seed.sources[0].snapshot = { ...seed.sources[0].snapshot, providers };
  store.base(seed); store.setVisible(true);
  let updateMode: (mode: 'visible' | 'hidden') => void = () => {};
  function Host() {
    const [mode, setMode] = useState<'visible' | 'hidden'>('visible');
    updateMode = setMode;
    const snapshot = useSyncExternalStore(f.controller.subscribe, f.controller.getSnapshot, f.controller.getSnapshot);
    const content = <Activity mode={mode}><section.Component /></Activity>;
    const body = toastStore ? <ToastProvider store={toastStore}>{content}</ToastProvider> : content;
    return <SettingsContext value={{ controller: f.controller, snapshot }}><ReloadBoundary>{body}</ReloadBoundary></SettingsContext>;
  }
  const view = await act(async () => render(
    <ConsoleDataProvider store={store}>{navigation ? <CurrentProjectContext value="A"><RoutedApp routes={[
      { name: 'settings', paths: ['/settings', /^\/settings\//], Screen: props => <SettingsScreen {...props} sections={[section]} /> },
      { name: 'tasks', paths: ['/tasks'], Screen: () => <h1>Tasks</h1> },
    ]} /></CurrentProjectContext> : <TablePreferencesProvider preferences={new TablePreferences()}><Host /></TablePreferencesProvider>}</ConsoleDataProvider>));
  return { ...f, store, setMode: (mode: 'visible' | 'hidden') => updateMode(mode), ...view };
}
