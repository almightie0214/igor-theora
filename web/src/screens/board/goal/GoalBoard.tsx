import { useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { Link } from 'react-aria-components';
import type { Key, SortDescriptor } from 'react-aria-components';
import { t } from '../../../app/language';
import { isCurrentTabClick, useNavigate } from '../../../app/navigation';
import { useProjectSelectionRevision } from '../../../header/HeaderServices';
import { Button, StatusIndicator } from '../../../parts/controls';
import { DataTable } from '../../../parts/table';
import type { TableColumn, TableGroup, TableItem } from '../../../parts/table';
import { useTablePreferences } from '../../../parts/table/preferences';
import { readPreference, writePreference } from '../../../shell/environment';
import { statusName } from '../../../shell/names';
import type { BoardContext } from '../BoardScreen';
import { BoardFocus } from '../BoardFocus';
import { useBoardSelection } from '../drag/Selection';
import { boardHref, boardTaskHref } from '../addresses';
import { useBoardRowEvents } from '../rowEvents';
import { goalKey, goalLabel, taskHint, taskKey, taskLabel, taskStatus } from '../model';
import type { BoardGoal } from '../model';
import { boardRows, ProjectCell, RowActions } from '../TaskCells';
import type { BoardRow } from '../TaskCells';
import { ended, groupKey, headKey, sortGoals, statuses } from './model';
import { useGoalData } from './projection';
import { GoalActions, GoalStatus, GoalTitle } from './GoalHead';
import { StatusFilter } from './StatusFilter';
import { headFeedback, taskFeedback, initialFeedback, LoadingGoals } from './ReadFeedback';
import './goal-board.css';

function projectFolds(): Set<string> {
  try {
    const values: unknown = JSON.parse(readPreference('boardProjectFolds') || '[]');
    return new Set(Array.isArray(values) ? values.filter(id => typeof id === 'string') : []);
  } catch { return new Set(); }
}
function initialFolds(): Map<Key, boolean> { return new Map([...projectFolds()].map(id => [groupKey('project', id), true])); }
export function GoalBoard(context: BoardContext) {
  const [folds, setFolds] = useState(initialFolds), [selected, setSelected] = useState<ReadonlySet<string>>(() => new Set());
  const revision = useProjectSelectionRevision(), [consumed, setConsumed] = useState(revision);
  if (consumed !== revision) { setConsumed(revision); setSelected(new Set()); }
  const data = useGoalData(context, folds, selected), navigate = useNavigate();
  const columns = goalColumns(context, <StatusFilter counts={data.counts} selected={selected} onChange={setSelected} />);
  const config = { widthKey: 'board', room: 'task', saved: context.address.project ? ['id', 'status'] : ['id', 'project', 'status'], columns };
  const { order } = useTablePreferences(config);
  const { items, collapsed } = goalItems(context, data, folds, order, selected);
  const selection = useBoardSelection(items, collapsed);
  const changeFolds = (next: Set<Key>) => {
    const updated = new Map(folds);
    const changed = items.filter(item => item.type === 'group' && item.collapsible !== false && next.has(item.id) !== collapsed.has(item.id));
    changed.forEach(item => updated.set(item.id, next.has(item.id)));
    setFolds(updated);
    const projects = context.projects.filter(project => changed.some(item => item.id === groupKey('project', project.id)));
    if (projects.length) {
      const saved = projectFolds();
      projects.forEach(project => { if (updated.get(groupKey('project', project.id))) saved.add(project.id); else saved.delete(project.id); });
      writePreference('boardProjectFolds', JSON.stringify([...saved]));
    }
  };
  const singleSelected = useMemo(
    () => (context.selectedTask ? new Set<Key>([encodeURIComponent(context.selectedTask)]) : new Set<Key>()),
    [context.selectedTask],
  );
  const activate = (id: Key) => {
    const task = items.flatMap(item => item.type === 'group' ? item.rows : [item]).find(row => row.id === id)?.value;
    if (task) context.onOpen(task);
  };
  const { handleSelection, containerProps } = useBoardRowEvents({
    selectionActive: selection.active, singleSelected,
    onSelectionChange: selection.onSelectionChange, onActivate: activate,
  });
  return <BoardFocus><div className="goal-board" {...containerProps}>
    {selection.bar}
    <DataTable {...config} label={t('Goal별')} items={items} collapsedKeys={collapsed} onCollapsedChange={changeFolds}
      selectionMode={selection.active ? 'multiple' : 'single'} selectionBehavior={selection.active ? 'toggle' : 'replace'}
      selectedKeys={selection.active ? selection.selectedKeys : singleSelected}
      onRowAction={selection.active ? undefined : activate}
      onSelectionChange={handleSelection}
      emptyState={<EmptyGoals context={context} filtered={Boolean(context.address.search || selected.size)}
        clear={() => { setSelected(new Set()); navigate(boardHref(context.address, 'goals', true)); }} />} />
  </div></BoardFocus>;
}
function EmptyGoals({ context, filtered, clear }: { context: BoardContext; filtered: boolean; clear: () => void }) {
  const { address, search, observation } = context;
  const complete = address.search ? search?.result && !search.result.partial : observation?.complete;
  if (!complete) {
    const pending = address.search ? search?.loading : observation?.pending;
    if (pending) return <LoadingGoals />;
    const readable = context.projects.some(project => (!address.project || project.id === address.project) && !project.error);
    return <p role="status">{address.search || readable ? t('일부 자료 미확인') : t('Goal 목록 미확인')}</p>;
  }
  return <p role="status">{filtered ? t('일치하는 Task가 없습니다.') : t('열린 Goal이 없습니다.')}
    {filtered && <Button onPress={clear}>{t('필터 지우기')}</Button>}</p>;
}
function goalColumns(context: BoardContext, filter: ReactNode): TableColumn<BoardRow>[] {
  const href = boardHref(context.address, 'goals');
  return [
    { id: 'id', label: 'ID', minWidth: 120, width: 150, kind: 'id', sortValue: () => 0, render: task => taskLabel(task) },
    ...(context.address.project ? [] : [{
      id: 'project', label: t('프로젝트'), minWidth: 100, width: 140, maxWidth: 140, kind: 'meta' as const,
      render: (task: BoardRow) => <ProjectCell task={task} />,
    }]),
    { id: 'task', label: t('제목'), minWidth: 180, kind: 'title', rowHeader: true, sortValue: task => task.title,
      render: task => <span className="board-task" data-board-key={taskKey(task)} data-running={taskStatus(task) === 'running'}>
        <Link href={boardTaskHref(task, href)} onClick={event => {
          if (!isCurrentTabClick(event)) return;
          event.preventDefault(); event.stopPropagation(); context.onOpen(task);
        }}>{task.title}</Link><span className="board-sr">{task.hint}</span></span> },
    { id: 'status', label: t('상태'), minWidth: 120, width: 150, kind: 'meta', headerActions: filter,
      sortValue: task => statuses.indexOf(taskStatus(task) as typeof statuses[number]), render: task => <StatusIndicator status={taskStatus(task)} /> },
    { id: 'actions', label: t('동작'), minWidth: 80, kind: 'actions', render: task => <RowActions task={task} onOpen={context.onOpen} /> },
  ];
}
function goalItems(context: BoardContext, data: ReturnType<typeof useGoalData>, folds: ReadonlyMap<Key, boolean>, order: SortDescriptor | undefined, selected: ReadonlySet<string>) {
  const items: TableItem<BoardRow>[] = [], collapsed = new Set<Key>();
  const tasksByGoal = new Map<string, BoardContext['allTasks'][number][]>();
  for (const task of context.allTasks) {
    const key = goalKey({ project: task.project, id: task.goal });
    const list = tasksByGoal.get(key) ?? [];
    list.push(task); tasksByGoal.set(key, list);
  }
  const add = (group: TableGroup<BoardRow>, fallback = false) => {
    items.push(group);
    const folded = folds.get(group.id) ?? fallback;
    if (folded) collapsed.add(group.id);
    return !folded;
  };
  const appendGoal = (goal: BoardGoal) => {
    const label = goalLabel(goal, context.projects), name = [goal.project_name, label, goal.title].filter(Boolean).join(' · ');
    const tasks = context.address.search ? data.rows : ended(goal) ? data.reads[goalKey(goal)]?.rows ?? [] : data.rows;
    const rows = boardRows(tasks.filter(task => task.project === goal.project && task.goal === goal.id)
      .filter(task => !selected.size || selected.has(taskStatus(task))).sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0)), context.projects)
      .map(task => ({ ...task, hint: taskHint(task, context.taskIndex, context.projects) }));
    const projectLabel = goal.project_name || goal.project;
    const open = add({ type: 'group', id: headKey(goal), label, leading: <span className="board-sr">{goal.project_name} · </span>,
      cells: {
        ...(context.address.project ? {} : { project: <span className="board-project" data-user title={projectLabel}>{projectLabel}</span> }),
        task: <GoalTitle goal={goal} goals={data.allGoals} projects={context.projects} />, status: <GoalStatus goal={goal} />,
        actions: <GoalActions goal={goal} name={name} tasks={tasksByGoal.get(goalKey(goal)) ?? []} />,
      },
      rows: rows.map(task => ({ id: encodeURIComponent(taskKey(task)), value: task, textValue: [task.project_name, taskLabel(task), task.title, statusName(taskStatus(task))].filter(Boolean).join(' · ') })),
    }, ended(goal));
    const feedback = ended(goal) && !context.address.search && taskFeedback(goalKey(goal), label, data.reads[goalKey(goal)]);
    if (open && feedback) items.push(feedback);
  };
  const appendSections = (goals: readonly BoardGoal[], project = '') => {
    sortGoals(goals.filter(goal => !ended(goal)), context.projects, order).forEach(appendGoal);
    const finished = goals.filter(ended), sources = data.sources.filter(source => !project || source.id === project);
    const { count, waiting } = finishedCount(context, data, selected, project);
    if (count || waiting) {
      const open = add({ type: 'group', id: data.band(project), label: `${t('끝난 Goal')} · ${waiting ? '—' : t('{0}개', count)}`, rows: [] }, true);
      if (open) {
        if (!context.address.search) sources.filter(source => source.finished?.goals).forEach(source => {
          const feedback = headFeedback(source.id, source.name, data.heads[source.id]);
          if (feedback) items.push(feedback);
        });
        sortGoals(finished, context.projects, order).forEach(appendGoal);
      }
    }
  };
  if (!data.grouping) appendSections(data.goals);
  else data.sources.forEach(source => {
    const goals = data.goals.filter(goal => goal.project === source.id);
    const { count, waiting } = finishedCount(context, data, selected, source.id);
    if (!goals.length && !count && !waiting) return;
    if (add({ type: 'group', id: groupKey('project', source.id), label: source.name, count: goals.filter(goal => !ended(goal)).length, rows: [] })) appendSections(goals, source.id);
  });
  if (items.length && context.observation?.pending && !context.address.search) items.unshift(initialFeedback());
  return { items, collapsed };
}
function finishedCount(context: BoardContext, data: ReturnType<typeof useGoalData>, selected: ReadonlySet<string>, project: string) {
  const sources = data.sources.filter(source => !project || source.id === project);
  const finished = data.goals.filter(goal => ended(goal) && (!project || goal.project === project));
  const eligible = !selected.size || selected.has('done') || selected.has('blocked');
  return { count: context.address.search || selected.size ? finished.length : sources.reduce((sum, source) => sum + (source.finished?.goals ?? 0), 0),
    waiting: !context.address.search && selected.size > 0 && eligible && sources.some(source => source.finished?.goals && !data.heads[source.id]?.rows) };
}
