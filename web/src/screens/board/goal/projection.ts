import { useCallback, useState } from 'react';
import type { Key } from 'react-aria-components';
import { panelRevision } from '../../../data';
import type { ConsoleState, Row, SourceSnapshot } from '../../../data';
import { reconcile } from '../../../data/merge';
import { useActiveSelector } from '../../detail/ExecutionControls';
import type { BoardContext } from '../BoardScreen';
import { goalKey } from '../model';
import type { BoardGoal, Project } from '../model';
import { ended, groupKey, headKey, matchesGoal, statusCounts } from './model';
import { useEndedTasks, useHeads } from './reads';

const emptyRevisions: Readonly<Record<string, string>> = {};
const closedGoalTables = ['tasks', 'goals', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'] as const;
type GoalSource = Project & { readonly finished: SourceSnapshot['finished'] };

function createGoalSourcesReader() {
  let prevProjects: readonly Project[] | undefined;
  let prevScope = '';
  let prevFinished: readonly (SourceSnapshot['finished'] | undefined)[] = [];
  let prevValue: readonly GoalSource[] | undefined;
  return (state: ConsoleState, projects: readonly Project[], scope: string): readonly GoalSource[] => {
    const scoped = projects.filter(project => !scope || project.id === scope);
    if (prevValue && prevProjects === projects && prevScope === scope && prevValue.length === scoped.length
      && prevValue.every((item, i) => item.id === scoped[i].id && prevFinished[i] === state.sources[item.id]?.finished)) {
      return prevValue;
    }
    const next = reconcile(prevValue, scoped.map(project => ({
      ...project, finished: state.sources[project.id]?.finished,
    })));
    prevProjects = projects; prevScope = scope;
    prevFinished = scoped.map(project => state.sources[project.id]?.finished);
    prevValue = next;
    return next;
  };
}

function createClosedRevisionsReader() {
  let prevKey = '[]';
  let prevValue: Readonly<Record<string, string>> = emptyRevisions;
  return (state: ConsoleState, key: string): Readonly<Record<string, string>> => {
    if (key === '[]') return emptyRevisions;
    const ids = JSON.parse(key) as string[];
    const next: Record<string, string> = {};
    let same = prevKey === key;
    for (const id of ids) {
      const rev = panelRevision(state, id, closedGoalTables);
      next[id] = rev;
      if (same && prevValue[id] !== rev) same = false;
    }
    if (same) return prevValue;
    prevKey = key; prevValue = next;
    return next;
  };
}

function useClosedRevisions(closedKey: string) {
  const [readRevisions] = useState(createClosedRevisionsReader);
  return useActiveSelector(
    useCallback(state => readRevisions(state, closedKey), [readRevisions, closedKey]),
    closedKey !== '[]',
  );
}

export function useGoalData(context: BoardContext, folds: ReadonlyMap<Key, boolean>, selected: ReadonlySet<string>) {
  const { address, projects, grouped, board } = context;
  const [readSources] = useState(createGoalSourcesReader);
  const sources = useActiveSelector(useCallback(
    state => readSources(state, projects, address.project),
    [readSources, projects, address.project],
  ));
  const grouping = grouped && !address.project;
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
  const currentKeys = new Set(board.goals.map(goalKey));
  const goals = address.search ? board.goals : [...board.goals, ...sources.flatMap(source =>
    (source.finished?.goals ? heads[source.id]?.rows ?? next[source.id]?.rows ?? [] : [])
      .map(goal => ({ ...goal, project: source.id, project_name: source.name }) as BoardGoal)
      .filter(goal => !currentKeys.has(goalKey(goal))))];
  const unique = [...new Map(goals.map(goal => [goalKey(goal), goal])).values()];
  const matching = unique.filter(goal => matchesGoal(goal, board.rows, address.search, selected));
  const demands = matching.filter(goal => ended(goal) && folds.get(headKey(goal)) === false
    && folds.get(band(goal.project)) === false && !(grouping && folds.get(groupKey('project', goal.project))));
  const closedKey = JSON.stringify(address.search ? []
    : [...new Set(demands.filter(goal => goal.status !== 'done').map(goal => goal.project))].sort());
  const revisions = useClosedRevisions(closedKey);
  const reads = useEndedTasks(address.search ? [] : demands.map(goal => ({ goal,
    revision: goal.status === 'done' ? 'done' : revisions[goal.project],
  })));
  const counts = new Map<string, number>();
  const counted = unique.filter(goal => address.search || !ended(goal));
  counted.forEach(goal => statusCounts(goal, board.rows, address.search).forEach((count, status) => counts.set(status, (counts.get(status) ?? 0) + count)));
  if (!address.search) sources.forEach(source => {
    counts.set('done', (counts.get('done') ?? 0) + (source.finished?.done ?? 0));
    counts.set('blocked', (counts.get('blocked') ?? 0) + (source.finished?.total ?? 0) - (source.finished?.done ?? 0));
  });
  return { ...board, sources, goals: matching, heads, headTimes: next, reads, counts, grouping, band };
}
