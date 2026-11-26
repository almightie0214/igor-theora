import { taskHref } from '../../app/address';
import type { Address, BoardView } from '../../app/address';
import type { BoardTask } from './model';

export function boardHref(address: Address, view: BoardView, clear = false) {
  const query = new URLSearchParams(address.query);
  for (const key of ['source', 'from', 'goal', 'run', 'decision', 'tab', 'raw', 'page']) query.delete(key);
  query.set('view', view);
  if (clear) query.delete('q');
  return '/tasks?' + query;
}
export function boardTaskHref(task: BoardTask, listHref: string) {
  const list = new URL(listHref, 'http://console.local');
  return taskHref(`${encodeURIComponent(task.goal)}/${encodeURIComponent(task.id)}`, task.project, 'tasks', list.searchParams);
}
