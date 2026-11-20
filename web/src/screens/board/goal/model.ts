import type { SortDescriptor } from 'react-aria-components';
import { goalKey, goalLabel, taskStatus } from '../model';
import type { BoardGoal, BoardTask, Project } from '../model';

export const statuses = ['running', 'paused', 'blocked', 'pending', 'done', 'closed'] as const;
export const ended = (goal: BoardGoal) => ['done', 'closed'].includes(goal.status);
export const groupKey = (kind: string, project = '') => encodeURIComponent(JSON.stringify([kind, project]));
export const headKey = (goal: BoardGoal) => encodeURIComponent(goalKey(goal));
export function statusCounts(goal: BoardGoal, tasks: readonly BoardTask[], query: string) {
  if (!query && ended(goal)) return new Map([
    ['done', goal.done ?? 0], ['blocked', goal.status === 'closed' ? (goal.total ?? 0) - (goal.done ?? 0) : 0],
  ]);
  const counts = new Map<string, number>();
  tasks.filter(task => task.project === goal.project && task.goal === goal.id).forEach(task => {
    const status = taskStatus(task); counts.set(status, (counts.get(status) ?? 0) + 1);
  });
  return counts;
}
export function matchesGoal(goal: BoardGoal, tasks: readonly BoardTask[], query: string, selected: ReadonlySet<string>) {
  const counts = statusCounts(goal, tasks, query);
  if (query && ![...counts.values()].some(count => count > 0)) return false;
  return !selected.size || [...counts].some(([status, count]) => count > 0 && selected.has(status));
}
export function sortGoals(goals: readonly BoardGoal[], projects: readonly Project[], order?: SortDescriptor) {
  if (order?.column !== 'id') return goals;
  return [...goals].sort((a, b) => (goalLabel(a, projects).localeCompare(goalLabel(b, projects), 'en', { numeric: true })
    || goalKey(a).localeCompare(goalKey(b), 'en')) * (order.direction === 'descending' ? -1 : 1));
}
