import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { Key } from 'react-aria-components';
import { t } from '../../app/language';
import type { Address } from '../../app/address';
import { StatusIndicator } from '../../parts/controls';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableGroup, TableItem } from '../../parts/table';
import { statusName } from '../../shell/names';
import { readPreference, writePreference } from '../../shell/environment';
import { goalKey, taskKey, taskLabel, taskStatus } from './model';
import type { BoardTask, Project } from './model';
import { GoalCell, ProgressCell, RowActions, RunningChips, TaskCell } from './TaskCells';
import type { BoardRow } from './TaskCells';
import { GoalFilter } from './GoalFilter';
import { BoardFocus } from './BoardFocus';
import { useBoardSelection } from './drag/Selection';
import { boardHref, boardTaskHref } from './addresses';

export type StatusBoardProps = {
  address: Address; tasks: readonly BoardRow[]; projects: readonly Project[];
  selected: string; onOpen: (task: BoardTask) => void; onToggle: (task: BoardTask) => void;
  filter: ReadonlySet<string>; onFilter: (filter: Set<string>) => void;
  chip: string; onChip: (chip: string) => void; grouped: boolean;
};
const projectKey = (id: string) => encodeURIComponent(JSON.stringify(['project', id]));
const rowKey = (task: BoardTask) => encodeURIComponent(taskKey(task));
function initialFolds(): Set<Key> {
  try {
    const value: unknown = JSON.parse(readPreference('boardProjectFolds') || '[]');
    return new Set(Array.isArray(value) ? value.filter(id => typeof id === 'string').map(projectKey) : []);
  } catch { return new Set(); }
}
export function StatusBoard(props: StatusBoardProps) {
  const { tasks, projects, filter, grouped, address, chip, onChip, selected, onToggle } = props;
  const [collapsed, setCollapsed] = useState(initialFolds);
  const filtered = tasks.filter(task => !filter.size || filter.has(goalKey({ project: task.project, id: task.goal })));
  const columns = useBoardColumns(props), grouping = grouped && !address.project;
  const items: TableItem<BoardRow>[] = grouping ? projects.flatMap(project => {
    const rows = filtered.filter(task => task.project === project.id);
    if (!rows.length) return [];
    const key = projectKey(project.id);
    const band: TableGroup<BoardRow> = { type: 'group', id: key, label: project.name, count: rows.length, rows: [],
      leading: <span className="board-prefix">{project.prefix || 'G'}</span> };
    return [band, ...collapsed.has(key) ? [] : statusGroups(rows, chip, undefined, project.id)];
  }) : statusGroups(filtered, chip, onChip);
  const selection = useBoardSelection(items, collapsed);
  const changeFolds = (next: Set<Key>) => {
    setCollapsed(next);
    const folds = [...next].flatMap(key => {
      const project = projects.find(project => projectKey(project.id) === key);
      return project ? [project.id] : [];
    });
    writePreference('boardProjectFolds', JSON.stringify(folds));
  };
  // Replace selection moves with arrow keys too. Only pointer selection opens a detail;
  // keyboard/touch/virtual activation is delivered by Aria's row action instead.
  const mouse = useRef(false);
  useLayoutEffect(() => () => { mouse.current = false; }, []);
  const toggle = (key: Key) => { const task = tasks.find(task => rowKey(task) === key); if (task) onToggle(task); };
  return <BoardFocus><div onPointerDownCapture={event => { mouse.current = event.pointerType === 'mouse'; }}
    onPointerUpCapture={() => { mouse.current = false; }} onPointerCancelCapture={() => { mouse.current = false; }}
    onKeyDownCapture={() => { mouse.current = false; }} onDoubleClickCapture={event => {
      const target = event.target;
      if (target instanceof Element && target.closest('tr')?.querySelector('[data-board-key]')
        && !target.closest('a,button,input,select,textarea,[role=slider]')) event.stopPropagation();
    }}>
    {selection.bar}
    {grouping && <div className="board-chips"><RunningChips tasks={filtered.filter(task => ['running', 'paused'].includes(taskStatus(task)))} value={chip} onChange={onChip} /></div>}
    <DataTable widthKey="board" room="task" saved={['goal', 'stage']} label={t('Task 보드')} columns={columns} items={items}
      collapsedKeys={collapsed} onCollapsedChange={changeFolds}
      selectionMode={selection.active ? 'multiple' : 'single'} selectionBehavior={selection.active ? 'toggle' : 'replace'}
      selectedKeys={selection.active ? selection.selectedKeys : new Set(selected ? [encodeURIComponent(selected)] : [])}
      onSelectionChange={keys => { if (selection.active) selection.onSelectionChange(keys); else if (mouse.current && keys !== 'all') toggle([...keys][0] ?? encodeURIComponent(selected)); }}
      onRowAction={selection.active ? undefined : toggle}
      defaultSortDescriptor={{ column: 'goal', direction: 'ascending' }} />
  </div></BoardFocus>;
}
function useBoardColumns({ address, tasks, projects, onOpen, filter, onFilter }: StatusBoardProps): TableColumn<BoardRow>[] {
  const listHref = boardHref(address, address.boardView ?? 'status');
  return useMemo(() => [
    { id: 'goal', label: 'Goal', minWidth: 140, width: 230, kind: 'meta',
      sortValue: task => `${projects.find(project => project.id === task.project)?.prefix || 'G'}-${String(task.goal_seq ?? 0).padStart(12, '0')}`,
      headerActions: <GoalFilter tasks={tasks} projects={projects} selected={filter} onChange={onFilter} />,
      render: task => <GoalCell task={task} /> },
    { id: 'task', label: 'Task', minWidth: 160, kind: 'title', rowHeader: true,
      sortValue: task => task.seq, render: task => <TaskCell task={task} href={boardTaskHref(task, listHref)} /> },
    { id: 'stage', label: t('진행'), minWidth: 140, width: 260, kind: 'meta', render: task => <ProgressCell task={task} /> },
    { id: 'actions', label: t('동작'), minWidth: 80, kind: 'actions', render: task => <RowActions task={task} onOpen={onOpen} /> },
  ], [listHref, tasks, projects, onOpen, filter, onFilter]);
}
function statusGroups(tasks: readonly BoardRow[], chip: string, onChip?: (chip: string) => void, project = ''): TableGroup<BoardRow>[] {
  return ['running', 'blocked', 'pending'].flatMap(status => {
    const rows = tasks.filter(task => taskStatus(task) === status || status === 'running' && taskStatus(task) === 'paused');
    if (!rows.length) return [];
    return [{ type: 'group', id: encodeURIComponent(JSON.stringify(['status', project, status])), label: statusName(status), count: rows.length,
      leading: <StatusIndicator status={status as 'running' | 'blocked' | 'pending'} label="" />,
      actions: status === 'running' && onChip ? <RunningChips tasks={rows} value={chip} onChange={onChip} /> : undefined,
      rows: rows.filter(task => status !== 'running' || !chip || taskStatus(task) === chip)
        .map(task => ({ id: rowKey(task), value: task, textValue: `${task.project_name} · ${taskLabel(task)} · ${task.title} · ${statusName(taskStatus(task))}` })),
    }];
  });
}
