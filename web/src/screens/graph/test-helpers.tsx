import { render, waitFor } from '@testing-library/react';
import { ConsoleDataProvider, ConsoleStore } from '../../data';
import { readAddress } from '../../app/address';
import { GraphScreen } from './GraphScreen';
import { HeaderToolsProvider } from '../../header/HeaderTools';
import { ExecutionProvider } from '../detail/ExecutionControls';
import type { Calculator } from './layout';

export const address = (path = '/tasks?view=graph') => readAddress(new URL(`http://localhost:3000${path}`));
export function seed(store: ConsoleStore, projects = ['A', 'B']) {
  store.base({ sources: projects.map(project => ({ project, current: project === 'A', after: 1, snapshot: {
    project: { id: project, name: project, prefix: project + 'L' },
    execution: { available: true, generation: 3 },
    goals: [{ id: 'G-1', seq: 1, title: `${project} Goal`, status: 'open' }, { id: 'G-2', seq: 2, title: `${project} Reference`, status: 'open' }],
    tasks: ['T-1', 'T-2', 'T-3', 'T-4'].map((id, i) => ({ id, goal: 'G-1', seq: i + 1, title: `${project} ${id}`, status: 'pending',
      links: id === 'T-1' ? [] : [id === 'T-4' ? 'T-2' : 'T-1'], waits: id === 'T-3' ? ['T-1'] : [], execution: { selected: true } })),
    graph_tasks: [{ id: 'T-5', goal: 'G-2', seq: 5, title: `${project} ref`, status: 'done', links: ['G-1/T-1'] }],
  } })) });
}
export function mount(store: ConsoleStore, path?: string, calculator?: Calculator) {
  const view = (url: string) => <ConsoleDataProvider store={store}><ExecutionProvider><HeaderToolsProvider><GraphScreen address={address(url)} calculator={calculator} /></HeaderToolsProvider></ExecutionProvider></ConsoleDataProvider>;
  const mounted = render(view(path ?? '/tasks?view=graph'));
  return { ...mounted, change: (url: string) => mounted.rerender(view(url)) };
}
export const group = (id = '["A","G-1"]') => [...document.querySelectorAll<HTMLElement>('[data-graph-goal]')].find(el => el.dataset.graphGoal === id)!;
export const node = (id: string, display = '["A","G-1"]') => [...group(display).querySelectorAll<HTMLElement>('[data-task]')].find(el => el.dataset.task === id)!;
export const key = (task: string, project = 'A') => JSON.stringify([project, 'G-1', task]);
export async function laidOut() { await waitFor(() => { if (!document.querySelector('.graph-node')) throw new Error('Graph not laid out'); }); }
