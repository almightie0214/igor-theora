import { useMemo } from 'react';
import { panelRevision, useDataSelector } from '../../data';
import { useRead } from './useRead';
import { unread } from './types';
import type { FinishedHeads, HistoryPage, SourceInfo, SourceReads } from './types';

const historyTables = ['tasks', 'goals', 'projects'];

/** Bounded finished reads for the visible list only: one head read and one history
 * page per source. Completion activity is never supplemented by detail reads.
 * When activeIds is supplied, inactive projects pause without discarding completed reads. */
export function useWorkspaceFinished(
  projects: readonly SourceInfo[],
  activeIds?: ReadonlySet<string>,
): Readonly<Record<string, SourceReads>> {
  const snapshot = useDataSelector(state => {
    const projectsRevision = Object.entries(state.signals)
      .filter(([, signal]) => (signal.tables.projects ?? 0) > 0)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([id, signal]) => [id, signal.tables.projects]);
    return {
      visible: state.visible,
      entries: projects.map(({ id, error }) => {
        const source = state.sources[id];
        const finished = source?.finished;
        return {
          id, error, hasSource: Boolean(source), goals: finished?.goals, rev: finished?.rev ?? '',
          historyRevision: !error && (finished?.goals ?? 0) > 0
            ? JSON.stringify([panelRevision(state, id, historyTables), projectsRevision]) : '',
        };
      }),
    };
  });
  const wanted = snapshot.entries.filter(entry => !entry.error && (entry.goals ?? 0) > 0);
  const isActive = (id: string) => !activeIds || activeIds.has(id);
  const heads = useRead<FinishedHeads>(wanted.map(({ id, rev }) => ({
    key: id, project: id, path: '/api/project-board?finished=1', revision: rev, active: isActive(id),
  })), snapshot.visible);
  const history = useRead<HistoryPage>(wanted.map(({ id, rev, historyRevision }) => ({
    key: id, project: id, path: '/api/project-done?view=goals&sort=completed&dir=desc&page=1',
    revision: JSON.stringify([rev, historyRevision]), active: isActive(id),
  })), snapshot.visible, mergeHistory);
  return useMemo(() => Object.fromEntries(snapshot.entries.flatMap(({ id, error, hasSource, goals }) => {
    if (error || !hasSource || (activeIds && !activeIds.has(id))) return [];
    const empty = (goals ?? 0) === 0;
    const sourceError = history[id]?.data?.projects?.find(project => project.id === id)?.error;
    const value: SourceReads = {
      heads: empty ? { phase: 'ready', fresh: snapshot.visible, data: { goals: [] } } : heads[id] ?? unread(),
      history: empty ? { phase: 'ready', fresh: snapshot.visible, data: { groups: [], total: 0, page: 1, projects: [] } }
        : history[id] ?? unread(),
    };
    if (sourceError) value.history = { ...value.history, phase: 'error', fresh: false, error: sourceError };
    return [[id, value]];
  })), [snapshot, heads, history, activeIds]);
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
