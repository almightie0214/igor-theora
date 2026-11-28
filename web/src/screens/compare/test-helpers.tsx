import { render } from '@testing-library/react';
import { applyLanguage } from '../../app/language';
import { CurrentProjectContext, useAddress } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { base } from '../../data/test-helpers';
import { HeaderServices } from '../../header/HeaderServices';
import { HeaderToolsProvider, HeaderToolSlot } from '../../header/HeaderTools';
import { ReloadActivity, ReloadBoundary } from '../../header/ReloadBoundary';
import type { ProjectPrefix } from '../board/model';
import { CompareScreen } from './CompareScreen';
import type { CandidatePage, Comparison, Report } from './types';

export const providers = [
  { id: 'codex', name: 'Codex', connected: true },
  { id: 'claude', name: 'Claude', connected: true },
  { id: 'xai', name: 'xAI', connected: false },
];
export const models = {
  codex: [{ id: 'impl', reasoning_efforts: ['low', 'medium', 'high'], service_tiers: [{ id: 'priority', name: 'Fast' }] }],
  claude: [{ id: 'review', reasoning_efforts: ['high'] }, { id: 'grade', reasoning_efforts: ['high'] }],
  xai: [{ id: 'disconnected-model', reasoning_efforts: ['high'] }],
};
export const report = (): Report => ({ id: 'G-12', goal: 'G-12', goal_seq: 12, title: '샘플 비교', created_at: '2026-01-01T00:00:00Z', stopped: true,
  grader: { provider: 'claude', model: 'grade' }, arms: [
    { name: 'a', provider: 'codex', model: 'impl', implementer: { provider: 'codex', model: 'impl', effort: 'high', fallback: [{ provider: 'claude', model: 'next' }] },
      reviewer: { provider: 'codex', model: 'review' }, without: ['delegate'], contracts: '123456789' },
    { name: 'b', provider: 'claude', model: 'other', implementer: { provider: 'claude', model: 'other' } },
  ], tasks: { total: 2, done: 1, running: 1 }, pairs_total: 1,
  summary: [{ arm: 'a', n: 1, passed: 1, grade_passed: 1, grade_blocking: 2, r1_passed: 1, rounds_mean: 1, questions: 3, outcomes: { failed: 1 }, findings: 2,
    cause_unresolved: 1, cause_total: 2, cache_rate: null, lines_median: null, implement_uncached: 12345, implement_output: 42 }],
  paired: [{ arm: 'b', n: 1, better: 1, equal: 0, worse: 0, rounds_delta: -1, wall_delta: 2, tokens_delta: 30, token_ratio: 2 }],
  pairs: [{ pair: 1, source: 'G-9/T-2', source_title: 'Original task', source_seq: { goal: 9, task: 2 },
    arms: { a: { task: 'T-21', status: 'done', finished: true, outcome: 'passed', grade: 'pass', grade_blocking: 2, attempt: 1, execution: 1, rounds: 1, tokens: 123, wall_min: 4 },
      b: { task: 'T-22', status: 'running', finished: false, attempt: 2, execution: 3, questions: 4 } } }],
});
export const comparison = (): Comparison => { const data = report(); return { ...data, pairs: 1 }; };
export const candidates = (): CandidatePage => ({ rows: [{ goal: 'G-9', id: 'T-2', goal_seq: 9, seq: 2, title: 'Original task', touches: 3 }],
  page: 1, total: 1, without_tools: ['delegate', 'run'] });
type CompareState = {
  report: Report; list: Comparison[]; candidates: CandidatePage; status: number;
  post: Promise<Response> | null; read: Promise<Response> | null; candidateReply: ((url: URL) => Promise<Response>) | null;
};
function compareRead(url: URL, state: CompareState, projects?: readonly ProjectPrefix[]) {
  if (url.pathname === '/api/projects') return Response.json({ projects: projects ?? [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
  if (url.pathname === '/api/design') return Response.json({ chats: [], projects: projects ?? [] });
  if (url.pathname === '/api/settings') return Response.json({ models });
  if (url.pathname === '/api/compare/candidates') return state.candidateReply?.(url) ?? Response.json(state.candidates);
  return state.read ?? Response.json(url.pathname === '/api/compare' ? { compares: state.list } : state.report);
}
export function mountCompare(path = '/compare?project=B', initialReport = report(), projects?: readonly ProjectPrefix[]) {
  window.history.replaceState({}, '', path);
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  const state: CompareState = { report: initialReport, list: [comparison()], candidates: candidates(), status: 200, post: null, read: null, candidateReply: null };
  const calls: { path: string; method: string; body: unknown }[] = [];
  const api = new ApiClient(async (path, init) => {
    const url = new URL(path, 'http://local'), method = init.method ?? 'GET';
    calls.push({ path, method, body: init.body ? JSON.parse(String(init.body)) as unknown : undefined });
    if (method === 'POST') return state.post ?? Response.json(state.status === 200 ? { goal: 'G-12' } : { error: 'write refused' }, { status: state.status });
    return compareRead(url, state, projects);
  });
  const store = new ConsoleStore(api);
  for (const project of ['A', 'B']) {
    const seed = base(project);
    seed.sources[0].snapshot = { ...seed.sources[0].snapshot, providers };
    store.base(seed);
  }
  store.setVisible(true);
  function Screen() { return <CompareScreen address={useAddress()} />; }
  const stage = (visible: boolean) => <><HeaderToolSlot name="create" /><ReloadActivity mode={visible ? 'visible' : 'hidden'}><Screen /></ReloadActivity></>;
  const content = (visible: boolean) => <ConsoleDataProvider store={store}><CurrentProjectContext value="A">{projects
    ? <HeaderServices>{stage(visible)}</HeaderServices>
    : <ReloadBoundary><HeaderToolsProvider>{stage(visible)}</HeaderToolsProvider></ReloadBoundary>}</CurrentProjectContext></ConsoleDataProvider>;
  const view = render(content(true));
  return { state, calls, store, ...view, show: (visible: boolean) => view.rerender(content(visible)) };
}
