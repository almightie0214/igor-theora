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
    goals: [{ id: 'g', seq: 1, title: `${project} Goal`, status: 'open' }, { id: 'h', seq: 2, title: `${project} Reference`, status: 'open' }],
    tasks: ['a', 'b', 'c', 'd'].map((id, i) => ({ id, goal: 'g', seq: i + 1, title: `${project} ${id}`, status: 'pending',
      links: id === 'a' ? [] : [id === 'd' ? 'b' : 'a'], waits: id === 'c' ? ['a'] : [], execution: { selected: true } })),
    graph_tasks: [{ id: 'ref', goal: 'h', seq: 5, title: `${project} ref`, status: 'done', links: ['g/a'] }],
  } })) });
}
export function mount(store: ConsoleStore, path?: string, calculator?: Calculator) {
  const view = (url: string) => <ConsoleDataProvider store={store}><ExecutionProvider><HeaderToolsProvider><GraphScreen address={address(url)} calculator={calculator} /></HeaderToolsProvider></ExecutionProvider></ConsoleDataProvider>;
  const mounted = render(view(path ?? '/tasks?view=graph'));
  return { ...mounted, change: (url: string) => mounted.rerender(view(url)) };
}
export const group = (id = '["A","g"]') => [...document.querySelectorAll<HTMLElement>('[data-graph-goal]')].find(el => el.dataset.graphGoal === id)!;
export const node = (id: string, display = '["A","g"]') => [...group(display).querySelectorAll<HTMLElement>('[data-task]')].find(el => el.dataset.task === id)!;
export const key = (task: string, project = 'A') => JSON.stringify([project, 'g', task]);
export async function laidOut() { await waitFor(() => { if (!document.querySelector('.graph-node')) throw new Error('Graph not laid out'); }); }
