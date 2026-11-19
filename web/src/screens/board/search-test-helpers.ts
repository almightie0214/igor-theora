import { ApiClient, ConsoleStore } from '../../data';
import { Requests, base } from '../../data/test-helpers';
import type { BoardTask, Project, SearchResult } from './model';

export const projects: readonly Project[] = [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BE' }];
export const task = (fields: Partial<BoardTask> = {}): BoardTask => ({
  id: 't', goal: 'g', project: 'A', status: 'ready', seq: 1, title: 'First', ...fields,
});
export function result(q = 'needle', matches: readonly BoardTask[] = [task()]): SearchResult {
  return { q, matches, goals: matches.map(row => ({ project: row.project, id: row.goal, status: 'open', title: 'Search Goal' })),
    projects, partial: false };
}
export function fixture(visible = true) {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(visible);
  for (const project of projects) {
    const message = base(project.id);
    store.base({ sources: message.sources.map(source => ({ ...source, snapshot: { ...source.snapshot,
      tasks: [task({ project: project.id })], goals: [{ id: 'g', title: project.name + ' Goal', status: 'open', seq: 1 }] } })) });
  }
  return { requests, store };
}
