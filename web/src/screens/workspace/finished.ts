import { useMemo } from 'react';
import { panelRevision, useDataSelector } from '../../data';
import { useRead } from './useRead';
import { sameRead, unread } from './types';
import type { FinishedHeads, HistoryPage, SourceInfo, SourceReads } from './types';

const historyTables = ['tasks', 'goals', 'projects'];

function sameSourceReads(a: SourceReads | undefined, b: SourceReads | undefined) {
  return a === b || (Boolean(a && b) && sameRead(a!.heads, b!.heads) && sameRead(a!.history, b!.history));
}

export function mergeFinishedMap(
  prev: Readonly<Record<string, SourceReads>>,
  next: Readonly<Record<string, SourceReads>>,
): { changed: boolean; value: Readonly<Record<string, SourceReads>> } {
  const prevKeys = Object.keys(prev);
  const nextKeys = Object.keys(next);
  if (prevKeys.length === nextKeys.length && nextKeys.every(key => sameSourceReads(prev[key], next[key]))) {
    return { changed: false, value: prev };
  }
  const merged: Record<string, SourceReads> = {};
  for (const key of nextKeys) {
    merged[key] = sameSourceReads(prev[key], next[key]) ? prev[key] : next[key];
  }
  return { changed: true, value: merged };
}

export type WorkspaceFinishedReads = {
  readonly active: Readonly<Record<string, SourceReads>>;
  readonly loaded: Readonly<Record<string, SourceReads>>;
};

function buildSourceReads(
  id: string,
  empty: boolean,
  visible: boolean,
  head: SourceReads['heads'] | undefined,
  hist: SourceReads['history'] | undefined,
): SourceReads {
  const sourceError = hist?.data?.projects?.find(project => project.id === id)?.error;
  const value: SourceReads = {
    heads: empty ? { phase: 'ready', fresh: visible, data: { goals: [] } } : head ?? unread(),
    history: empty ? { phase: 'ready', fresh: visible, data: { groups: [], total: 0, page: 1, projects: [] } }
      : hist ?? unread(),
  };
  if (sourceError) value.history = { ...value.history, phase: 'error', fresh: false, error: sourceError };
  return value;
}

/** Bounded finished reads for the visible list only: one head read and one history
 * page per source. Completion activity is never supplemented by detail reads.
 * When activeIds is supplied, inactive projects pause without discarding completed reads:
 * `active` holds only active projects for list views while `loaded` retains already-loaded
 * finished reads across all readable projects for read-only search without starting new reads. */
export function useWorkspaceFinishedReads(
  projects: readonly SourceInfo[],
  activeIds?: ReadonlySet<string>,
): WorkspaceFinishedReads {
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
  return useMemo(() => {
    const active: Record<string, SourceReads> = {};
    const loaded: Record<string, SourceReads> = {};
    for (const { id, error, hasSource, goals } of snapshot.entries) {
      if (error || !hasSource) continue;
      const empty = (goals ?? 0) === 0;
      const head = heads[id];
      const hist = history[id];
      const hasData = !empty && (head?.data !== undefined || hist?.data !== undefined);
      const isInScope = !activeIds || activeIds.has(id);
      if (isInScope) {
        const value = buildSourceReads(id, empty, snapshot.visible, head, hist);
        active[id] = value;
        if (hasData) loaded[id] = value;
      } else if (hasData) {
        loaded[id] = buildSourceReads(id, false, snapshot.visible, head, hist);
      }
    }
    return { active, loaded };
  }, [snapshot, heads, history, activeIds]);
}

export function useWorkspaceFinished(
  projects: readonly SourceInfo[],
  activeIds?: ReadonlySet<string>,
): Readonly<Record<string, SourceReads>> {
  return useWorkspaceFinishedReads(projects, activeIds).active;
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
