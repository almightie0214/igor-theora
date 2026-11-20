import { render } from '@testing-library/react';
import { afterAll, beforeAll } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage } from '../../app/language';
import { RoutedApp } from '../../app/RoutedApp';
import { useAddress } from '../../app/navigation';
import { HeaderToolsProvider } from '../../header/HeaderTools';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { ApiClient, ConsoleStore, ConsoleDataProvider } from '../../data';
import type { Fetch } from '../../data';
import type { BoardTask, Project } from './model';
import { BoardScreen } from './BoardScreen';
import type { BoardSlots } from './BoardScreen';
import route from './route';

const documentConstructor = window.Document;
beforeAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }));
afterAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }));
export const task = (id = 't', extra: Partial<BoardTask> = {}): BoardTask => ({
  id, goal: 'g', project: 'A', title: `Task ${id}`, seq: 1, status: 'ready', attempt: 2, round: 3, ...extra,
});
export function language(code = 'ko') {
  const english: Record<string, string> = { 'Task 보드': 'Task board', '시작': 'Start', '대기': 'Waiting', '진행': 'Progress', '동작': 'Actions',
    '상태별': 'By status', 'Goal별': 'By Goal', '그래프': 'Graph', '보드 보기': 'Board view', '시작 대기': 'Waiting to start' };
  applyLanguage({ langCode: code, languages: [], t: (id, ...args) => (code === 'en' ? english[id] || id : id)
    .replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
}
export function fixture(tasks: readonly BoardTask[] | null = defaultTasks(), options: { path?: string; fetch?: Fetch; slots?: BoardSlots; projects?: Project[]; beta?: readonly BoardTask[] | null; screenOnly?: boolean; seed?: boolean; sources?: string[]; registryRead?: () => Response | Promise<Response> } = {}) {
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); localStorage.clear();
  history.replaceState({}, '', options.path ?? '/tasks?project=A&view=status');
  const calls: { path: string; init: RequestInit }[] = [];
  let projects = options.projects ?? [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const api = new ApiClient(async (path, init) => {
    calls.push({ path, init });
    if (path === '/api/projects') return options.registryRead ? options.registryRead() : new Response(JSON.stringify({ projects }));
    if (path === '/api/design' && init.method !== 'POST') return new Response(JSON.stringify({ chats: [], projects }));
    return options.fetch ? options.fetch(path, init) : new Response('{}');
  });
  const store = new ConsoleStore(api); store.setVisible(true);
  const seed = (ids = options.sources ?? ['A', 'B']) => store.base({ sources: ids.map(id => ({ project: id, current: id === 'A', after: 1, snapshot: {
    project: { id, name: id === 'A' ? 'Alpha' : 'Beta', prefix: id === 'A' ? 'AL' : 'BE' }, tasks: id === 'A' ? tasks : options.beta === undefined ? [] : options.beta,
    execution: { generation: 10, available: true },
  } })) });
  if (options.seed !== false) seed();
  const routes = [{ ...route, Screen: (props: Parameters<typeof BoardScreen>[0]) => <BoardScreen {...props} slots={options.slots} /> }];
  const view = render(<ConsoleDataProvider store={store}>{options.screenOnly
    ? <ExecutionProvider><HeaderToolsProvider><ScreenOnly /></HeaderToolsProvider></ExecutionProvider> : <RoutedApp routes={routes} />}</ConsoleDataProvider>);
  return { store, calls, seed, setProjects: (next: Project[]) => { projects = next; store.tables({ project: 'A', tables: ['projects'] }); }, ...view };
}
function ScreenOnly() { return <BoardScreen address={useAddress()} />; }
export function defaultTasks() {
  return ['active', 'paused', 'blocked', 'ready', 'pending', 'done', 'closed'].map((id, seq) => task(id, {
    seq: seq + 1, goal_seq: 7, goal_title: 'Column Goal',
    status: id === 'active' ? 'ready' : id === 'closed' ? 'blocked' : id as BoardTask['status'], closed: id === 'closed',
    execution: { selected: id === 'active', active: id === 'active' },
    blocked_reason: id === 'blocked' ? 'choose branch\nsecond line' : '', deps: id === 'pending' ? ['ready'] : [],
  }));
}
