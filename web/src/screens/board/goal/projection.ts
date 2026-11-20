import { useCallback, useState } from 'react';
import type { Key } from 'react-aria-components';
import { panelRevision, useDataSelector } from '../../../data';
import type { Row } from '../../../data';
import type { BoardContext } from '../BoardScreen';
import { boardData, goalKey } from '../model';
import type { BoardGoal } from '../model';
import { ended, groupKey, headKey, matchesGoal, statusCounts } from './model';
import { useEndedTasks, useHeads } from './reads';

export function useGoalData(context: BoardContext, folds: ReadonlyMap<Key, boolean>, selected: ReadonlySet<string>) {
  const { address, projects, search, grouped } = context;
  const projection = useDataSelector(useCallback(state => ({
    ...boardData(state, projects, address.project, address.search, search?.result),
    sources: projects.filter(project => !address.project || project.id === address.project).map(project => ({
      ...project, finished: state.sources[project.id]?.finished,
      revision: panelRevision(state, project.id, ['tasks', 'goals']),
    })),
  }), [projects, address.project, address.search, search?.result]));
  const grouping = grouped && !address.project;
  const sources = projection.sources;
  const band = (project: string) => groupKey('finished', grouping ? project : '');
  const eligible = !selected.size || selected.has('done') || selected.has('blocked');
  const heads = useHeads(sources.map(source => ({ project: source.id, rev: source.finished?.rev ?? '', open: folds.get(band(source.id)) === false,
    read: !address.search && eligible && !source.error && !(grouping && folds.get(groupKey('project', source.id)))
      && (folds.get(band(source.id)) === false || selected.has('done') || selected.has('blocked')),
  })));
  // Retain last successful identities while a new revision is pending or fails.
  const [previous, setPrevious] = useState<Readonly<Record<string, { rows: readonly Row[]; at: string }>>>({});
  const next = { ...previous };
  const changed = sources.some(source => heads[source.id]?.rows && heads[source.id].rows !== previous[source.id]?.rows);
  if (changed) {
    sources.forEach(source => {
      const rows = heads[source.id]?.rows;
      if (rows && rows !== previous[source.id]?.rows) next[source.id] = { rows, at: new Date().toISOString() };
    });
    setPrevious(next);
  }
  const currentKeys = new Set(projection.goals.map(goalKey));
  const goals = address.search ? projection.goals : [...projection.goals, ...sources.flatMap(source =>
    (source.finished?.goals ? heads[source.id]?.rows ?? next[source.id]?.rows ?? [] : [])
      .map(goal => ({ ...goal, project: source.id, project_name: source.name }) as BoardGoal)
      .filter(goal => !currentKeys.has(goalKey(goal))))];
  const unique = [...new Map(goals.map(goal => [goalKey(goal), goal])).values()];
  const matching = unique.filter(goal => matchesGoal(goal, projection.rows, address.search, selected));
  const demands = matching.filter(goal => ended(goal) && folds.get(headKey(goal)) === false
    && folds.get(band(goal.project)) === false && !(grouping && folds.get(groupKey('project', goal.project))));
  const reads = useEndedTasks(address.search ? [] : demands.map(goal => ({ goal,
    revision: goal.status === 'done' ? 'done' : sources.find(source => source.id === goal.project)!.revision,
  })));
  const counts = new Map<string, number>();
  const counted = unique.filter(goal => address.search || !ended(goal));
  counted.forEach(goal => statusCounts(goal, projection.rows, address.search).forEach((count, status) => counts.set(status, (counts.get(status) ?? 0) + count)));
  if (!address.search) sources.forEach(source => {
    counts.set('done', (counts.get('done') ?? 0) + (source.finished?.done ?? 0));
    counts.set('blocked', (counts.get('blocked') ?? 0) + (source.finished?.total ?? 0) - (source.finished?.done ?? 0));
  });
  return { ...projection, goals: matching, heads, headTimes: next, reads, counts, grouping, band };
}
