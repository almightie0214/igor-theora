import type { TaskStatus } from '../../parts/controls/Status';

export type Project = { id: string; name: string; prefix?: string; error?: string };
export type Task = {
  project: string; project_name?: string; goal: string; goal_seq?: number; goal_title?: string;
  id: string; seq?: number; title: string; status: TaskStatus; attempt?: number | null;
  execution?: { active?: boolean; stopping?: boolean };
  merged_commit?: string; updated_at?: string; closed?: boolean;
};
export type Group = {
  project: string; project_name?: string; goal: string; goal_seq?: number; goal_title: string;
  goal_status: string; goal_done: number; goal_total: number; closed?: boolean;
  completed_at?: string; activity_at?: string; attempts: number; count: number; rows: readonly Task[];
};
export type GoalOption = { value: string; label: string; count: number };
export type DonePage = {
  projects: readonly Project[]; partial?: boolean; registry_error?: string;
  view: 'goals' | 'tasks'; rows: readonly Task[]; groups: readonly Group[];
  total: number; page: number; goal_options?: readonly GoalOption[];
};
export type SortField = 'goal' | 'task' | 'attempt' | 'completed';
export type Order = { sort: SortField; dir: 'asc' | 'desc' };
export const defaultOrder: Order = { sort: 'completed', dir: 'desc' };
export function nextOrder(order: Order | undefined, sort: SortField): Order | undefined {
  const first = sort === 'attempt' || sort === 'completed' ? 'desc' : 'asc';
  if (order?.sort !== sort) return { sort, dir: first };
  return order.dir === first ? { sort, dir: first === 'asc' ? 'desc' : 'asc' } : undefined;
}
export const goalHref = (goal: string, project: string) => `/goal/${encodeURIComponent(goal)}?project=${encodeURIComponent(project)}`;
export const goalNumber = (project: string, seq: number | undefined, id: string, projects: readonly Project[]) =>
  seq ? `${projects.find(item => item.id === project)?.prefix || 'G'}-${seq}` : id;
export const groupKey = (group: Pick<Group, 'project' | 'goal'>) => encodeURIComponent(JSON.stringify([group.project, group.goal]));
export const taskKey = (task: Pick<Task, 'project' | 'goal' | 'id'>) => encodeURIComponent(JSON.stringify([task.project, task.goal, task.id]));
