import { render } from '@testing-library/react';
import { afterAll, beforeAll } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage } from '../../app/language';
import { RoutedApp } from '../../app/RoutedApp';
import { useAddress } from '../../app/navigation';
import { HeaderToolsProvider } from '../../header/HeaderTools';
import { ExecutionProvider } from '../detail/ExecutionControls';
import workspaceRoute from '../workspace/route';
import type { Row, SourceSnapshot } from '../../data';
import { ApiClient, ConsoleStore, ConsoleDataProvider } from '../../data';
import type { Fetch } from '../../data';
import type { Route } from '../../app/route';
import type { BoardTask, Project } from './model';
import { BoardScreen } from './BoardScreen';
import route from './route';

const documentConstructor = window.Document;
beforeAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }));
afterAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }));
export const task = (id = 'T-1', extra: Partial<BoardTask> = {}): BoardTask => ({
  id, goal: 'G-7', project: 'A', title: `Task ${id}`, seq: 1, status: 'ready', attempt: 2, round: 3, human_questions: [], pending_inputs: [], ...extra,
});
export function language(code = 'ko') {
  const english: Record<string, string> = { 'Task 보드': 'Task board', '시작': 'Start', '대기': 'Waiting', '진행': 'Progress', '동작': 'Actions',
    '상태별': 'By status', 'Goal별': 'By Goal', '그래프': 'Graph', '보드 보기': 'Board view', '시작 대기': 'Waiting to start' };
  applyLanguage({ langCode: code, languages: [], t: (id, ...args) => (code === 'en' ? english[id] || id : id)
    .replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
}
function detailResponse(url: URL, project: string, source: SourceSnapshot | undefined, server: Map<string, BoardTask>) {
  const rows = [...new Map([...server.values(), ...(source?.tasks ?? [])]
    .filter(row => (row.project ?? project) === project).map(row => [JSON.stringify([project, row.goal, row.id]), row])).values()];
  const [, , kind, goal, id] = url.pathname.split('/').map(decodeURIComponent);
  const tasks = rows.filter(row => row.goal === goal).map(row => ({ human_questions: [], pending_inputs: [], ...row, project }));
  if (kind === 'task') {
    const row = tasks.find(row => row.id === id);
    return row ? Response.json({ spec: '', ...row }) : Response.json({ error: 'not found' }, { status: 404 });
  }
  const head = source?.goals?.find(row => row.id === goal);
  return Response.json({ id: goal, title: goal, status: 'open', spec: '', design: '', ...head, project, tasks });
}
async function cacheGoalTasks(url: URL, response: Response, project: string, server: Map<string, BoardTask>) {
  if (!response.ok || !url.pathname.startsWith('/api/goal-tasks/')) return response;
  const body = await response.clone().json() as { tasks?: Row[] };
  for (const row of body.tasks ?? []) {
    const task = { ...row, project, goal: decodeURIComponent(url.pathname.slice('/api/goal-tasks/'.length)) } as BoardTask;
    server.set(JSON.stringify([project, task.goal, task.id]), task);
  }
  return response;
}
function defaultLogRead(path: string, method = 'GET') {
  if (method !== 'GET') return;
  if (path.startsWith('/api/log/')) return Response.json([]);
  if (path.startsWith('/log/')) return new Response('');
}
function defaultShellRead(path: string, method: string, projects: Project[], registryRead?: () => Response | Promise<Response>) {
  if (path === '/api/projects') return registryRead ? registryRead() : new Response(JSON.stringify({ projects }));
  if (path === '/api/design' && method !== 'POST') return new Response(JSON.stringify({ chats: [], projects }));
  if (method !== 'GET') return;
  if (path === '/api/quotas') return Response.json([]);
  if (path === '/api/settings') return Response.json({ roles: {}, models: {} });
}
export function fixture(tasks: readonly BoardTask[] | null = defaultTasks(), options: { path?: string; fetch?: Fetch; routes?: readonly Route[]; projects?: Project[]; beta?: readonly BoardTask[] | null; screenOnly?: boolean; sidebarCollapsed?: boolean; seed?: boolean; sources?: string[]; serverTasks?: readonly BoardTask[]; detailFetch?: Fetch; registryRead?: () => Response | Promise<Response> } = {}) {
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); localStorage.clear();
  if (options.sidebarCollapsed) localStorage.setItem('shell:sidebar', 'true');
  history.replaceState({}, '', options.path ?? '/tasks?project=A&view=status');
  const calls: { path: string; init: RequestInit }[] = [];
  let projects = options.projects ?? [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const server = new Map<string, BoardTask>((options.serverTasks ?? []).map(row => [JSON.stringify([row.project, row.goal, row.id]), row]));
  const api: ApiClient = new ApiClient(async (path, init): Promise<Response> => {
    calls.push({ path, init });
    const shellRead = defaultShellRead(path, init.method ?? 'GET', projects, options.registryRead);
    if (shellRead) return shellRead;
    const url = new URL(path, 'http://fixture'), project = url.searchParams.get('project') ?? 'A';
    if (/^\/api\/(task|goal)\//.test(url.pathname)) {
      if (options.detailFetch) return options.detailFetch(path, init);
      return detailResponse(url, project, store.getSnapshot().sources[project], server);
    }
    // Like Task detail, log reads are a built-in fixture dependency, not a
    // deferred board/action request. Keep them in calls above.
    const logRead = defaultLogRead(url.pathname, init.method);
    if (logRead) return logRead;
    const response = options.fetch ? await options.fetch(path, init) : new Response('{}');
    return cacheGoalTasks(url, response, project, server);
  });
  const store = new ConsoleStore(api); store.setVisible(true);
  const seed = (ids = options.sources ?? ['A', 'B']) => store.base({ sources: ids.map(id => ({ project: id, current: id === 'A', after: 1, snapshot: {
    project: { id, name: id === 'A' ? 'Alpha' : 'Beta', prefix: id === 'A' ? 'AL' : 'BE' }, tasks: id === 'A' ? tasks : options.beta === undefined ? [] : options.beta,
    execution: { generation: 10, available: true },
  } })) });
  if (options.seed !== false) seed();
  const routes = [workspaceRoute, ...options.routes ?? [], route];
  const view = render(<ConsoleDataProvider store={store}>{options.screenOnly
    ? <ExecutionProvider><HeaderToolsProvider><ScreenOnly /></HeaderToolsProvider></ExecutionProvider> : <RoutedApp routes={routes} />}</ConsoleDataProvider>);
  return { store, calls, seed, setProjects: (next: Project[]) => { projects = next; store.tables({ project: 'A', tables: ['projects'] }); }, ...view };
}
function ScreenOnly() { return <BoardScreen address={useAddress()} />; }
export function defaultTasks() {
  return (['active', 'paused', 'blocked', 'ready', 'pending', 'done', 'closed'] as const).map((kind, seq) => task(`T-${seq + 1}`, {
    title: `Task ${kind}`, seq: seq + 1, goal_seq: 7, goal_title: 'Column Goal',
    status: kind === 'active' ? 'ready' : kind === 'closed' ? 'blocked' : kind, closed: kind === 'closed',
    execution: { selected: kind === 'active', active: kind === 'active' },
    blocked_reason: kind === 'blocked' ? 'choose branch\nsecond line' : '', deps: kind === 'pending' ? ['T-4'] : [],
  }));
}
