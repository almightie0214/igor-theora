import { panelRevision, useDataSelector } from '../../data';
import { useRead } from './useRead';
import { unread } from './types';
import type { FinishedHeads, HistoryPage, SourceInfo, SourceReads } from './types';

const historyTables = ['tasks', 'goals'];

/** Bounded finished reads for the visible list only: one head read and one history
 * page per source. Completion activity is never supplemented by detail reads. */
export function useWorkspaceFinished(projects: readonly SourceInfo[]): Readonly<Record<string, SourceReads>> {
  const state = useDataSelector(value => value);
  const wanted = projects.filter(project => !project.error && (state.sources[project.id]?.finished?.goals ?? 0) > 0);
  const heads = useRead<FinishedHeads>(wanted.map(({ id }) => ({ key: id, project: id, path: '/api/project-board?finished=1',
    revision: state.sources[id].finished!.rev })), state.visible);
  const history = useRead<HistoryPage>(wanted.map(({ id }) => ({ key: id, project: id,
    path: '/api/project-done?view=goals&sort=completed&dir=desc&page=1',
    revision: JSON.stringify([state.sources[id].finished!.rev, panelRevision(state, id, historyTables)]) })), state.visible, mergeHistory);
  return Object.fromEntries(projects.map(({ id, error }) => {
    const empty = !error && state.sources[id]?.finished?.goals === 0;
    const sourceError = history[id]?.data?.projects?.find(project => project.id === id)?.error;
    const value: SourceReads = {
      heads: empty ? { phase: 'ready', fresh: state.visible, data: { goals: [] } } : heads[id] ?? unread(),
      history: empty ? { phase: 'ready', fresh: state.visible, data: { groups: [], total: 0, page: 1, projects: [] } }
        : history[id] ?? unread(),
    };
    if (sourceError) value.history = { ...value.history, phase: 'error', fresh: false, error: sourceError };
    return [id, value];
  }));
}
/** A failed source keeps its earlier groups; other sources' newer pages stand. */
function mergeHistory(next: HistoryPage, previous?: HistoryPage): HistoryPage {
  const failed = new Set(next.projects?.filter(project => project.error).map(project => project.id));
  const stale = previous?.groups.filter(group => failed.has(group.project)) ?? [];
  return { ...next, groups: [...next.groups ?? [], ...stale] };
}
/** Only the history projection owns completion activity. Goal edit or closed times are not completion. */
export function completionActivity(project: string, goal: { id: string }, reads?: SourceReads) {
  const group = reads?.history.data?.groups?.find(group => group.project === project && group.goal === goal.id);
  return { activityAt: validTime(group?.activity_at), completedAt: validTime(group?.completed_at) };
}
function validTime(at?: string): string | undefined {
  return at && !at.startsWith('0001-01-01') && Number.isFinite(Date.parse(at)) ? at : undefined;
}
