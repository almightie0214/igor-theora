import type { ConsoleState } from '../../data';
import { reconcile } from '../../data/merge';
import { boardData, goalLabel, taskEnded, taskKey } from '../board/model';
import type { BoardGoal, BoardTask, Project, SearchResult } from '../board/model';
import type { Topology } from './layout';

export type GraphTask = BoardTask & { readonly links?: readonly string[] };
export type GraphNode = { task: GraphTask; outside: boolean; match: boolean; originLabel: string };
export type GraphGoal = BoardGoal & {
  readonly stopped?: boolean;
  readonly waits_for?: readonly { goal: string; seq?: number; kind?: string }[];
};
export type Group = { key: string; goal: GraphGoal; label: string; nodes: Record<string, GraphNode>; topology: string; allOn: boolean; waits: { id: string; kind?: string; label: string }[] };
export const refKey = (task: GraphTask, id: string) => taskKey({ project: task.project,
  goal: id.includes('/') ? id.split('/')[0] : task.goal, id: id.includes('/') ? id.split('/')[1] : id });
export const goalHref = (goal: { id: string; project: string }) => `/goal/${encodeURIComponent(goal.id)}?project=${encodeURIComponent(goal.project)}`;

export function topology(nodes: readonly GraphNode[]): Topology {
  const ids = new Set(nodes.map(n => taskKey(n.task))), edges: Topology['edges'] = [];
  for (const { task, outside } of nodes) {
    if (outside) continue;
    for (const kind of ['links', 'waits'] as const) {
      for (const id of [...new Set(task[kind] ?? [])].sort()) {
        const source = refKey(task, id), target = taskKey(task);
        if (ids.has(source)) edges.push({ id: JSON.stringify([source, target, kind]), source, target, wait: kind === 'waits' });
      }
    }
  }
  return { nodes: nodes.map(n => ({ id: taskKey(n.task) })), edges };
}
function sourceGroups(source: ReturnType<typeof boardData>['graph_sources'][number], state: ConsoleState, projects: readonly Project[], query: string) {
  const all = [...source.tasks, ...source.graph_tasks] as GraphTask[];
  const matched = new Set(source.rows.map(taskKey));
  return source.goals.filter(g => !['done', 'closed'].includes(g.status)).flatMap(goal => {
    const own = all.filter(task => task.goal === goal.id);
    const waits = ((goal as GraphGoal).waits_for ?? []).map(wait => ({ id: wait.goal, kind: wait.kind,
      label: goalLabel({ project: goal.project, id: wait.goal, seq: wait.seq }, projects) }));
    if (!own.length || query && !own.some(task => matched.has(taskKey(task)))) return [];
    const refs = new Set(own.flatMap(task => [...(task.links ?? []), ...(task.waits ?? [])].map(id => refKey(task, id))));
    const nodes = [...own, ...all.filter(task => task.goal !== goal.id && refs.has(taskKey(task)))]
      .sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0) || taskKey(a).localeCompare(taskKey(b)))
      .map(task => ({ task, outside: task.goal !== goal.id, match: !!query && matched.has(taskKey(task)),
        originLabel: goalLabel({ project: task.project, id: task.goal, seq: task.goal_seq }, projects) }));
    const unfinished = (state.sources[source.project]?.tasks ?? []).filter(row => row.goal === goal.id && !row.closed && !taskEnded(row as BoardTask));
    const allOn = unfinished.length > 0 && unfinished.every(row => {
      const execution = (row as BoardTask).execution;
      return !execution?.stopping && (execution?.selected || execution?.active);
    });
    return [{ key: JSON.stringify([goal.project, goal.id]), goal, label: goalLabel(goal, projects), nodes: Object.fromEntries(nodes.map(node => [taskKey(node.task), node])),
      topology: JSON.stringify(topology(nodes)), allOn, waits }];
  });
}
/** The projection lifetime belongs to a mounted screen, not an individual search response. */
export function createGraphProjection() {
  let previous: Record<string, Group> | undefined;
  return (...args: Parameters<typeof graphData>) => {
    previous = reconcile(previous, graphData(...args));
    return previous;
  };
}

export function graphData(state: ConsoleState, projects: readonly Project[], project: string, query: string, result: SearchResult | null): Record<string, Group> {
  const board = boardData(state, projects, project, query, result);
  const groups = board.graph_sources.flatMap(source => sourceGroups(source, state, projects, query));
  return Object.fromEntries(groups.map(group => [group.key, group]));
}
