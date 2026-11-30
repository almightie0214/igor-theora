import { render } from '@testing-library/react';
import { CurrentProjectContext } from '../../app/navigation';
import { RoutedApp } from '../../app/RoutedApp';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { base } from '../../data/test-helpers';
import { HeaderServices } from '../../header/HeaderServices';
import { Shell } from '../../shell/Shell';
import { aggregate, fixture } from './charts/testData';
import type { UsageAnalysisData } from './charts';
import type { QuotaAccount } from './QuotaAccounts';
import route from './route';

export const range = 'from=2026-01-01T00%3A00%3A00Z&to=2026-01-05T00%3A00%3A00Z&zone=UTC&by=model&bucket=day&project=all';
export const quotaRows = (): QuotaAccount[] => [
  { key: 'codex', rank: 1, name: 'alpha@example.invalid', provider: 'codex', connected: true, state: 'active', plan: 'Pro', credits: 0, observed_at: '2026-01-01T00:00:00Z', windows: [
    { label: '5h', used_percent: 123.4, resets_at: '2099-01-01T00:00:00Z' },
  ] },
  { key: 'codex-2', rank: 2, name: 'codex-2', provider: 'codex', connected: true, tracked: false, kind: 'api_key', state: 'rejected', reason: 'denied <safe>', observed_at: '', error: 'untracked error' },
  { key: 'gone', rank: 3, name: 'Disconnected', provider: 'claude', connected: false, observed_at: '', windows: [] },
];
export function data(query: URLSearchParams): UsageAnalysisData {
  const original = fixture();
  return { ...original, from: query.get('from')!, to: query.get('to')!, zone: query.get('zone')!, by: query.get('by')!, bucket: query.get('bucket')!,
    series: [{ ...aggregate, at: '2026-01-01T00:00:00Z' }],
    facets: { project: [{ value: 'A', count: 2 }, { value: 'B', count: 1 }], provider: [{ value: 'codex', count: 2 }, { value: 'claude', count: 1 }],
      account: [{ value: 'all', count: 1 }, { value: null, count: 1 }], model: [{ value: 'm1', count: 1 }, { value: 'm2', count: 2 }] },
    rows: [{ ...aggregate, key: 'm1' }, { ...aggregate, key: 'm2' }],
    observations: original.observations!.slice(0, 2),
    relations: original.relations!.slice(0, 1).map(row => ({ ...row, intervals: row.intervals.slice(0, 1), cycle: { start: '2026-01-01T00:00:00Z', end: '2026-01-04T00:00:00Z', reason: '' } })),
    filters: Object.fromEntries(['project', 'provider', 'model', 'account'].filter(k => query.has(k) && !(k === 'project' && query.get(k) === 'all')).map(k => [k, query.getAll(k)])) };
}

type UsageFixtureOptions = {
  quotas?: QuotaAccount[];
  quotaReply?: Promise<Response> | null;
  quotaStatus?: number;
  engine?: string;
  providers?: { id: string; name: string }[];
  judge?: Record<string, unknown>;
};

function createUsageFixture(path: string, options: UsageFixtureOptions) {
  window.history.replaceState({}, '', path);
  const calls: { url: URL; init: RequestInit }[] = [];
  const state = {
    reply: null as Promise<Response> | null, status: 200, postStatus: 200, postReply: null as Promise<Response> | null,
    quotaStatus: options.quotaStatus ?? 200, quotaReply: options.quotaReply ?? null as Promise<Response> | null,
    empty: false, quotas: options.quotas ?? quotaRows(),
    projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] as { id: string; name: string; prefix?: string }[],
  };
  const api = new ApiClient(async (requestPath, init) => {
    const url = new URL(requestPath, 'http://local'); calls.push({ url, init });
    if (url.pathname === '/api/usage') {
      if (state.reply) return state.reply;
      if (state.status !== 200) return Response.json({ error: 'analysis failed' }, { status: state.status });
      const value = data(url.searchParams);
      return Response.json(state.empty ? { ...value, total: { ...aggregate, coverage: { ...aggregate.coverage, total: 0 } }, rows: [], series: [], facets: {} } : value);
    }
    if (url.pathname === '/api/quotas') {
      if (state.quotaReply) return state.quotaReply;
      return state.quotaStatus === 200 ? Response.json(state.quotas) : Response.json({ error: 'quota read failed' }, { status: state.quotaStatus });
    }
    if (url.pathname === '/quota/refresh') {
      if (state.postReply) return state.postReply;
      if (state.postStatus !== 200) return Response.json({ error: 'portal unavailable' }, { status: state.postStatus });
    }
    if (url.pathname === '/api/projects') return Response.json({ projects: state.projects });
    if (url.pathname === '/api/design') return Response.json({ projects: state.projects, chats: [] });
    return Response.json({});
  });
  const store = new ConsoleStore(api), initial = base();
  initial.sources[0].snapshot = {
    ...initial.sources[0].snapshot,
    ...(options.engine ? { engine: { state: options.engine } } : {}),
    providers: options.providers ?? [{ id: 'codex', name: 'Codex' }, { id: 'coral', name: 'Coral' }, { id: 'claude', name: 'Claude' }, { id: 'hive', name: 'Hive' }],
    judge: options.judge ?? {
      name: 'Jev', url: 'https://typesafe.invalid', status: '정상', pc_month_cost: '$4.2000', cap: '$5', percent: 84,
      today: { requests: 1, input: 1, output: 1, cost: '$1' }, month: { requests: 2, input: 2, output: 2, cost: '$2' }, all: { requests: 3, input: 3, output: 3, cost: '$3' },
    },
  };
  store.base(initial); store.setVisible(true);
  const reads = () => calls.filter(call => call.url.pathname === '/api/usage');
  const latest = () => reads().at(-1)!.url.searchParams;
  return { state, store, calls, reads, latest };
}

export function mountUsage(path = '/usage?' + range, options: UsageFixtureOptions = {}) {
  const fixtureState = createUsageFixture(path, options);
  const view = render(<ConsoleDataProvider store={fixtureState.store}><CurrentProjectContext value="A"><RoutedApp routes={[route,
    { name: 'tasks', paths: ['/tasks'], Screen: () => <main><h1>Tasks</h1><label>Message<input /></label></main> },
  ]} /></CurrentProjectContext></ConsoleDataProvider>);
  return { ...view, ...fixtureState };
}

/** Mounts Shell + SideMenu over UsagePanelProvider to test the real sidebar footer menu boundary. */
export function mountUsagePanel(options: UsageFixtureOptions & { compact?: boolean; path?: string } = {}) {
  const { compact = false, path = '/tasks', ...rest } = options;
  window.innerWidth = 1440;
  window.dispatchEvent(new Event('resize'));
  localStorage.setItem('shell:sidebar', String(compact));
  const fixtureState = createUsageFixture(path, rest);
  const view = render(
    <ConsoleDataProvider store={fixtureState.store}>
      <CurrentProjectContext value="A">
        <HeaderServices>
          <Shell>
            <main>
              <label>Message<input /></label>
            </main>
          </Shell>
        </HeaderServices>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
  return { ...view, ...fixtureState };
}
