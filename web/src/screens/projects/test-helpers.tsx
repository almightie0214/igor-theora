import { act, render, screen, waitFor } from '@testing-library/react';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { Fetch, SourceSnapshot } from '../../data';
import { HeaderServices } from '../../header/HeaderServices';
import { HeaderToolSlot } from '../../header/HeaderTools';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { ProjectsScreen } from './ProjectsScreen';
import type { Inspect, Project } from './model';

export const projects: Project[] = [
  { id: 'A', name: 'Alpha', path: '/work/alpha', prefix: 'A', branch: 'main' },
  { id: 'B', name: 'Beta', path: '/work/beta', prefix: 'B', branch: 'develop' },
];
export function snapshot(project: Project): SourceSnapshot {
  return { project, goals: [{ id: 'open', seq: 1, title: 'Open goal', summary: 'Summary', status: 'open', done: 1, total: 3 }],
    tasks: [{ id: 'one', title: 'One', status: 'ready', goal: 'open', execution: { selected: false } }],
    finished: { rev: '1', goals: 1, done: 2, total: 2 }, counts: { running: 1, pending: 2, ready: 3 },
    execution: { available: project.id === 'A', generation: 1, auto_start: false },
    engine: { state: 'running', projects: [{ path: project.path, status: 'running' }] } };
}
export const gitInspect: Inspect = { state: 'git', branch: 'main', head: 'main', branches: ['main', 'develop'], theora: true, actions: { init: false, files: [] } };
export const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
export function harness(override?: (path: string, init: RequestInit) => Promise<Response | undefined>, entries = projects) {
  const requests: { path: string; init: RequestInit }[] = [];
  const fetcher: Fetch = async (path, init) => {
    requests.push({ path, init });
    const reply = await override?.(path, init);
    if (reply) return reply;
    if (path === '/api/projects') return json({ projects: entries });
    if (path === '/api/design') return json({ chats: [] });
    if (path.includes('/api/project-board')) return json({ goals: [{ id: 'ended', title: 'Finished goal', seq: 2, status: 'done', done: 2, total: 2 }] });
    if (path.startsWith('/api/project/inspect')) return json(gitInspect);
    throw new Error('unexpected request: ' + path);
  };
  const store = new ConsoleStore(new ApiClient(fetcher));
  store.setVisible(true);
  store.base({ sources: entries.map((project, i) => ({ project: project.id, current: i === 0, after: 0, snapshot: snapshot(project) })) });
  const view = () => <ConsoleDataProvider store={store}><ExecutionProvider><HeaderServices>
    <HeaderToolSlot name="create" /><ProjectsScreen />
  </HeaderServices></ExecutionProvider></ConsoleDataProvider>;
  const show = async () => {
    window.history.replaceState(null, '', '/projects');
    render(view());
    await screen.findByRole('link', { name: entries[0].name });
    await waitFor(() => { if (requests.length < 2) throw new Error('registry pending'); });
  };
  const rows = (project: string, patch: SourceSnapshot) => act(() => store.rows({ source: project, ...patch }));
  return { store, requests, show, rows };
}
