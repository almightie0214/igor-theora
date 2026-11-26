import { render } from '@testing-library/react';
import { applyLanguage } from '../../app/language';
import { CurrentProjectContext } from '../../app/navigation';
import { RoutedApp } from '../../app/RoutedApp';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { base } from '../../data/test-helpers';
import { SettingsScreen } from './SettingsScreen';
import type { SettingsSection } from './contract';
import type { ModelCatalog, SettingsData } from './types';

export const initialSettings = (): SettingsData => ({
  revision: 'r0', limits: { max_parallel_tasks: 2, compaction_percent: 50, human_wait: '20m' },
  tools: { run_idle_timeout: '30m' }, cache: { chat_minutes: 10 },
  judge: { mode: 'jev', enabled: true, ready: false, monthly_usd_cap: 5, key: false, google_key: false, unused: ['uicheck'] },
  retrieval: { method: 'decision', provider: 'gemini', model: 'gemini-embedding-001', url: '' },
  retro: { every: '1d', at: '03:00', configured: true },
  accounts: [{ provider: 'codex', connected: true }, { provider: 'agy', connected: true }],
});
export function language() {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }, { code: 'en', name: 'English' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
}
export function mountSettings(path = '/settings/execution', options: {
  running?: boolean;
  sections?: readonly SettingsSection[];
  providers?: readonly { id: string; name: string; connected: boolean; cli?: boolean }[];
  data?: SettingsData;
} = {}) {
  window.history.replaceState({}, '', path);
  const state = { data: options.data ?? initialSettings(), status: 200,
    models: { codex: [{ id: 'sol' }, { id: 'hidden', listed: false }], agy: [{ id: 'cli' }] } as ModelCatalog,
    modelsRead: null as Promise<Response> | null,
    read: null as Promise<Response> | null, post: null as Promise<Response> | null };
  const calls: { path: string; full: string; method: string; body: Record<string, unknown> }[] = [];
  const api = new ApiClient(async (url, init) => {
    const method = init.method ?? 'GET', body = init.body ? JSON.parse(String(init.body)) as Record<string, unknown> : {};
    const parsed = new URL(url, 'http://local'), path = parsed.pathname, full = parsed.pathname + parsed.search;
    if (path === '/api/quotas') return Response.json([]);
    calls.push({ path, full, method, body });
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/settings/models') return state.modelsRead ?? Response.json(state.models);
    if (path === '/api/settings/cache') return Response.json({ since: '2026-01-01T00:00:00Z', rows: [
      { provider: 'claude', model: 'opus', effect: null, counts: { compaction: 2, prefix: 1, reinput: 6000 } },
    ] });
    if (method === 'GET' && path === '/api/settings') return state.read ?? Response.json(state.data);
    if (state.post) return state.post;
    if (state.status !== 200) return Response.json({ error: 'save refused' }, { status: state.status });
    return saveResponse(path, body, state);
  });
  const store = new ConsoleStore(api), initial = base('A');
  initial.sources[0].snapshot = { ...initial.sources[0].snapshot, engine: { state: options.running ? 'running' : 'stopped' },
    ...(options.providers ? { providers: options.providers } : {}) };
  store.base(initial); store.setVisible(true);
  const view = render(<ConsoleDataProvider store={store}><CurrentProjectContext value="A"><RoutedApp routes={[
    { name: 'settings', paths: ['/settings', /^\/settings\/[^/]+$/], Screen: props => <SettingsScreen {...props} sections={options.sections ?? []} /> },
    { name: 'tasks', paths: ['/tasks'], Screen: () => <h1>Tasks</h1> },
  ]} /></CurrentProjectContext></ConsoleDataProvider>);
  return { state, calls, store, ...view };
}
function saveResponse(path: string, body: Record<string, unknown>, state: { data: SettingsData }) {
  const before = state.data.revision, after = `${before}x`;
  if ('revision' in body && body.revision !== before) return Response.json({ error: 'conflict' }, { status: 409 });
  applyWrite(path, body, state);
  if ('revision' in body) state.data.revision = after;
  if (['/judge/key', '/judge/delete', '/retro/run'].includes(path)) return Response.json({});
  if (path === '/judge/enabled') return Response.json({ enabled: body.enabled });
  if (path === '/settings/retro') return Response.json({ previous_revision: before, revision: after });
  return Response.json({ previous_revision: before, revision: state.data.revision, snapshot_revision: state.data.revision,
    judge: state.data.judge, retrieval: state.data.retrieval, retro: state.data.retro });
}
function applyWrite(path: string, body: Record<string, unknown>, state: { data: SettingsData }) {
  const keyField = body.service === 'google' ? 'google_key' : 'key';
  if (path === '/settings/limits') {
    const limits = Object.fromEntries(Object.entries(body).filter(([key]) => key !== 'revision' && key !== 'run_idle_timeout'));
    state.data.limits = { ...state.data.limits, ...limits } as SettingsData['limits'];
    if ('run_idle_timeout' in body) state.data.tools = { ...state.data.tools, run_idle_timeout: String(body.run_idle_timeout) };
  }
  if (path === '/settings/cache') state.data.cache = { chat_minutes: Number(body.chat_minutes) };
  if (path === '/judge/settings') state.data.judge = { ...state.data.judge, ...body };
  if (path === '/retrieval/save') state.data.retrieval = { ...body } as SettingsData['retrieval'];
  if (path === '/settings/retro') state.data.retro = body.retro as SettingsData['retro'];
  if (path === '/retro/run') state.data.retro = { ...state.data.retro, running: true };
  if (path === '/judge/cap') state.data.judge = { ...state.data.judge, monthly_usd_cap: Number(body.monthly_usd_cap) };
  if (path === '/judge/key') state.data.judge = { ...state.data.judge, [keyField]: true };
  if (path === '/judge/delete') state.data.judge = { ...state.data.judge, [keyField]: false };
  if (path === '/judge/enabled') state.data.judge = { ...state.data.judge, enabled: Boolean(body.enabled) };
}
