import { render } from '@testing-library/react';
import { afterAll, beforeAll } from 'vitest';
import type { ScreenProps } from '../../app/route';
import { RoutedApp } from '../../app/RoutedApp';
import { ApiClient } from '../../data/api';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { base, deferred } from '../../data/test-helpers';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import route from './route';
import type { DonePage, Group, Task } from './types';

export const projects = [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BE' }];
export const at = '2026-01-01T01:00:00Z';
export const first: Task = { project: 'A', goal: 'G-2', goal_seq: 2, goal_title: 'Alpha Goal', id: 'T-1', seq: 1,
  title: 'Implementation', status: 'done', attempt: 0, merged_commit: '', updated_at: at };
export const second: Task = { ...first, project: 'B', goal: 'G-10', goal_seq: 10, goal_title: 'Beta Goal', id: 'T-2',
  title: 'Final review', attempt: null, merged_commit: '0123456789abcdef', updated_at: '2026-01-02T02:00:00Z' };
export function group(task: Task, overrides: Partial<Group> = {}): Group {
  return { project: task.project, goal: task.goal, goal_seq: task.goal_seq, goal_title: task.goal_title!,
    goal_status: 'open', goal_done: 1, goal_total: 2, attempts: task.attempt ?? 0, count: 1, rows: [task], ...overrides };
}
function taskDetailResponse(task: Task) {
  return {
    project: task.project,
    project_name: projects.find(project => project.id === task.project)?.name ?? task.project,
    goal: task.goal, goal_seq: task.goal_seq ?? 1, goal_title: task.goal_title ?? task.goal,
    id: task.id, seq: task.seq ?? 1, title: task.title, status: task.status,
    attempt: task.attempt ?? 0, round: 0, merged_commit: task.merged_commit ?? '',
    updated_at: task.updated_at ?? at, closed: Boolean(task.closed),
    human_questions: [], pending_inputs: [], related: [],
  };
}
export class Server {
  paths: string[] = [];
  signals: (AbortSignal | null | undefined)[] = [];
  taskSignals: (AbortSignal | null | undefined)[] = [];
  data: DonePage = { projects, view: 'goals', rows: [first, second], groups: [group(first), group(second, {
    goal_status: 'done', goal_done: 1, goal_total: 1, completed_at: second.updated_at,
  })], total: 2, page: 1, goal_options: [
    { value: 'A/G-2', label: 'AL-2 | Alpha Goal', count: 1 }, { value: 'B/G-10', label: 'BE-10 | Beta Goal', count: 1 },
  ] };
  taskDetails = new Map<string, Task>();
  failure = '';
  headFailure = false;
  taskFailure = false;
  gate?: ReturnType<typeof deferred<Response>>;
  headsGate?: ReturnType<typeof deferred<Response>>;
  tasksGate?: ReturnType<typeof deferred<Response>>;
  heads = [{ id: 'G-3', seq: 3, title: 'Ended Goal', status: 'done', done: 1, total: 1 },
    { id: 'G-4', seq: 4, title: 'Closed without done Tasks', status: 'closed', done: 0, total: 1 }];
  private findTask(project: string, goal: string, id: string): Task {
    const custom = this.taskDetails.get(`${project}/${goal}/${id}`);
    if (custom) return custom;
    const all = [...this.data.rows, ...this.data.groups.flatMap(entry => entry.rows)];
    return all.find(entry => entry.project === project && entry.goal === goal && entry.id === id)
      ?? { ...first, project, goal, id, title: `${project} ${goal}/${id}` };
  }
  private detailReply(url: URL, project: string): Response | null {
    const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
    if (url.pathname.startsWith('/api/task/')) {
      const [goal = '', id = ''] = url.pathname.slice('/api/task/'.length).split('/');
      return json(taskDetailResponse(this.findTask(project, decodeURIComponent(goal), decodeURIComponent(id))));
    }
    if (url.pathname.startsWith('/api/goal/')) {
      const goal = decodeURIComponent(url.pathname.slice('/api/goal/'.length));
      const all = [...this.data.rows, ...this.data.groups.flatMap(entry => entry.rows), ...this.taskDetails.values()];
      const unique = [...new Map(all.filter(entry => entry.project === project && entry.goal === goal).map(entry => [entry.id, entry])).values()];
      return json({
        project, id: goal, seq: unique[0]?.goal_seq ?? 1, title: unique[0]?.goal_title ?? goal,
        status: 'done', summary: '', design: '', spec: '',
        tasks: (unique.length ? unique : [this.findTask(project, goal, 'T-1')]).map(taskDetailResponse),
      });
    }
    if (url.pathname.startsWith('/api/log/')) return json({ runs: [], after: 0 });
    if (url.pathname === '/api/decisions') return json({ project, rows: [], total: 0, page: 1, goal_options: [] });
    return null;
  }
  private finishedReply(url: URL, init?: RequestInit): Promise<Response> | Response | null {
    const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
    if (url.pathname === '/api/project-board') {
      if (this.headsGate) { const gate = this.headsGate; this.headsGate = undefined; return gate.promise; }
      return this.headFailure ? json({ error: 'heads down' }, 500) : json({ goals: this.heads });
    }
    if (url.pathname.startsWith('/api/goal-tasks/')) {
      this.taskSignals.push(init?.signal);
      if (this.tasksGate) { const gate = this.tasksGate; this.tasksGate = undefined; return gate.promise; }
      return this.taskFailure ? json({ error: 'tasks down' }, 500)
        : json({ status: url.pathname.endsWith('/G-3') ? 'done' : 'closed', tasks: [{ ...first, id: 'T-1', title: 'Lazy child', status: url.pathname.endsWith('/G-3') ? 'done' : 'blocked' }] });
    }
    return null;
  }
  fetch = async (path: string, init?: RequestInit): Promise<Response> => {
    this.paths.push(path);
    const url = new URL(path, 'http://fixture.test');
    const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
    const project = url.searchParams.get('project') || 'A';
    if (url.pathname === '/api/projects') return json({ projects });
    if (url.pathname === '/api/design') return json({ chats: [], projects });
    if (url.pathname === '/api/project-done') {
      this.signals.push(init?.signal);
      if (this.gate) { const gate = this.gate; this.gate = undefined; return gate.promise; }
      return this.failure ? json({ error: this.failure }, 500)
        : json({ ...this.data, view: url.searchParams.get('view'), page: Number(url.searchParams.get('page')) });
    }
    return await this.finishedReply(url, init) ?? this.detailReply(url, project) ?? json({});
  };
  reads(prefix = '/api/project-done') { return this.paths.filter(path => path.startsWith(prefix)); }
  query() { return new URL(this.reads().at(-1)!, 'http://fixture.test').searchParams; }
}
function Detail({ address }: ScreenProps) { return <h1>Detail {address.goal}/{address.taskId} from={address.list}</h1>; }
function Goal({ address }: ScreenProps) { return <h1>Workspace {address.path}</h1>; }
const popoverStyle = document.createElement('style');
popoverStyle.textContent = '[popover]:not([data-popover-open]) { display: none; }';
const prevShowPopover = HTMLElement.prototype.showPopover;
const prevHidePopover = HTMLElement.prototype.hidePopover;
beforeAll(() => {
  if (typeof HTMLElement.prototype.showPopover !== 'function') {
    document.head.appendChild(popoverStyle);
    HTMLElement.prototype.showPopover = function showPopover(this: HTMLElement) { this.setAttribute('data-popover-open', ''); };
    HTMLElement.prototype.hidePopover = function hidePopover(this: HTMLElement) { this.removeAttribute('data-popover-open'); };
  }
});
afterAll(() => {
  popoverStyle.remove();
  if (prevShowPopover) HTMLElement.prototype.showPopover = prevShowPopover;
  else Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
  if (prevHidePopover) HTMLElement.prototype.hidePopover = prevHidePopover;
  else Reflect.deleteProperty(HTMLElement.prototype, 'hidePopover');
});

export function mount(url = '/done', server = new Server(), { sidebarCollapsed = true } = {}) {
  if (sidebarCollapsed) localStorage.setItem('shell:sidebar', 'true');
  else localStorage.removeItem('shell:sidebar');
  window.history.replaceState(null, '', url);
  const store = new ConsoleStore(new ApiClient(server.fetch));
  for (const project of projects) {
    const snapshot = base(project.id);
    store.base({ sources: [{ ...snapshot.sources[0], snapshot: { ...snapshot.sources[0].snapshot, project } }] });
  }
  store.setVisible(true);
  const preferences = new TablePreferences();
  const view = render(<TablePreferencesProvider preferences={preferences}><ConsoleDataProvider store={store}>
    <RoutedApp routes={[route, { name: 'detail', paths: [/^\/task\//], when: address => address.list !== 'done', Screen: Detail },
      { name: 'goal', paths: [/^\/goal\//], Screen: Goal }]} />
  </ConsoleDataProvider></TablePreferencesProvider>);
  return { store, server, ...view };
}
