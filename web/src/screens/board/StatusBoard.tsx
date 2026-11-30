import { createContext, memo, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { Key } from 'react-aria-components';
import { langCode, t } from '../../app/language';
import type { Address } from '../../app/address';
import { StatusIndicator } from '../../parts/controls';
import { DataTable } from '../../parts/table';
import type { DataTableProps, TableColumn, TableRow } from '../../parts/table';
import { statusName } from '../../shell/names';
import { readPreference, writePreference } from '../../shell/environment';
import { useProjectSelectionRevision } from '../../header/HeaderServices';
import { goalKey, taskKey, taskLabel, taskStatus } from './model';
import type { BoardTask, Project } from './model';
import { GoalCell, ProgressCell, ProjectCell, RowActions, RunningChips, TaskCell } from './TaskCells';
import type { BoardRow } from './TaskCells';
import { GoalFilter } from './GoalFilter';
import type { GoalFilterProps } from './GoalFilter';
import { BoardFocus } from './BoardFocus';
import { StatusGroupActions, StatusGroupContext, useStatusGroupExecution } from './GroupExecution';
import { useBoardSelection } from './drag/Selection';
import { boardHref, boardTaskHref } from './addresses';
import { useBoardRowEvents } from './rowEvents';
import { BoardRowStore, BoardRowStoreContext, sameStructuralItems, useBoardRow } from './rowStore';
import type { RowSlot, StructuralGroup, StructuralItem } from './rowStore';

export type StatusBoardProps = {
  address: Address; tasks: readonly BoardRow[]; projects: readonly Project[];
  selectedTask?: string;
  onOpen: (task: BoardTask) => void;
  filter: ReadonlySet<string>; onFilter: (filter: Set<string>) => void;
  chip: string; onChip: (chip: string) => void; grouped: boolean;
};
const projectKey = (id: string) => encodeURIComponent(JSON.stringify(['project', id]));
const rowKey = (task: BoardTask) => encodeURIComponent(taskKey(task));
const defaultSort = { column: 'goal', direction: 'ascending' } as const;
const savedColumns = ['goal', 'stage'] as const;
const savedAllProjectColumns = ['project', 'goal', 'stage'] as const;
const GoalFilterContext = createContext<GoalFilterProps | null>(null);
const StatusDataTable = memo(function StatusDataTable({ scopeRevision: _scopeRevision, ...props }: DataTableProps<RowSlot> & { scopeRevision: number }) {
  void _scopeRevision;
  return <DataTable {...props} />;
});

function GoalFilterSlot() {
  const props = useContext(GoalFilterContext);
  return props ? <GoalFilter {...props} /> : null;
}
function SlotProjectCell({ slot }: { slot: RowSlot }) {
  return <ProjectCell task={useBoardRow(slot)} />;
}
function SlotGoalCell({ slot }: { slot: RowSlot }) {
  return <GoalCell task={useBoardRow(slot)} />;
}
function SlotTaskCell({ slot, listHref, onOpen }: { slot: RowSlot; listHref: string; onOpen: (task: BoardTask) => void }) {
  const task = useBoardRow(slot);
  return <TaskCell task={task} href={boardTaskHref(task, listHref)} onOpen={onOpen} />;
}
function SlotProgressCell({ slot }: { slot: RowSlot }) {
  return <ProgressCell task={useBoardRow(slot)} />;
}
function SlotRowActions({ slot, onOpen }: { slot: RowSlot; onOpen: (task: BoardTask) => void }) {
  return <RowActions task={useBoardRow(slot)} onOpen={onOpen} />;
}

const rowTextValue = (task: BoardRow) => [task.project_name, taskLabel(task), task.title, statusName(taskStatus(task))].filter(Boolean).join(' · ');

function toTableRow(task: BoardRow, prefixByProject: ReadonlyMap<string, string>): TableRow<RowSlot> {
  const id = rowKey(task);
  const sortGoal = `${prefixByProject.get(task.project) || 'G'}-${String(task.goal_seq ?? 0).padStart(12, '0')}`;
  return {
    id,
    value: { key: id, sortProject: task.project_name || task.project, sortGoal, sortSeq: task.seq ?? 0, initial: task },
    textValue: rowTextValue(task),
  };
}

function initialFolds(): Set<Key> {
  try {
    const value: unknown = JSON.parse(readPreference('boardProjectFolds') || '[]');
    return new Set(Array.isArray(value) ? value.filter(id => typeof id === 'string').map(projectKey) : []);
  } catch { return new Set(); }
}

function buildStructuralItems(
  grouping: boolean, projects: readonly Project[], filtered: readonly BoardRow[],
  collapsed: ReadonlySet<Key>, chip: string, onChip: (chip: string) => void,
): StructuralItem[] {
  const prefixes = new Map(projects.map(project => [project.id, project.prefix || 'G']));
  if (!grouping) return statusGroups(filtered, prefixes, chip, onChip);
  return projects.flatMap(project => {
    const rows = filtered.filter(task => task.project === project.id);
    if (!rows.length) return [];
    const key = projectKey(project.id), prefix = project.prefix || 'G';
    const band: StructuralGroup = {
      type: 'group', id: key, label: project.name, count: rows.length, rows: [],
      structuralKey: `${langCode}|${project.name}|${prefix}|${rows.length}`,
      leading: <span className="board-prefix">{prefix}</span>,
    };
    return [band, ...collapsed.has(key) ? [] : statusGroups(rows, prefixes, chip, undefined, project.id)];
  });
}

function useStableItems(next: StructuralItem[]) {
  const [committed, setCommitted] = useState(next);
  if (!sameStructuralItems(committed, next)) {
    setCommitted(next);
    return next;
  }
  return committed;
}

export function StatusBoard(props: StatusBoardProps) {
  const { tasks, projects, filter, onFilter, grouped, address, chip, onChip, onOpen, selectedTask = '' } = props;
  const scopeRevision = useProjectSelectionRevision();
  const [collapsed, setCollapsed] = useState(initialFolds);
  const [rowStore] = useState(() => new BoardRowStore());
  const boardRef = useRef<HTMLDivElement>(null);
  const filtered = useMemo(
    () => tasks.filter(task => !filter.size || filter.has(goalKey({ project: task.project, id: task.goal }))),
    [tasks, filter],
  );
  const taskByKey = useMemo(() => new Map(tasks.map(task => [rowKey(task), task])), [tasks]);
  const columns = useBoardColumns(props), grouping = grouped && !address.project;
  const candidateItems = useMemo(
    () => buildStructuralItems(grouping, projects, filtered, collapsed, chip, onChip),
    [grouping, projects, filtered, collapsed, chip, onChip],
  );
  const items = useStableItems(candidateItems);
  const selection = useBoardSelection(items, collapsed, slot => taskByKey.get(slot.key) ?? slot.initial);
  const groupExec = useStatusGroupExecution(projects, boardRef);
  const groupContext = useMemo(
    () => ({ tasks: filtered, projects, chip, onChip, busy: groupExec.busy, onAsk: groupExec.onAsk }),
    [filtered, projects, chip, onChip, groupExec.busy, groupExec.onAsk],
  );
  const singleSelected = useMemo(
    () => (selectedTask ? new Set<Key>([encodeURIComponent(selectedTask)]) : new Set<Key>()),
    [selectedTask],
  );
  const goalFilterValue = useMemo<GoalFilterProps>(() => ({ tasks, projects, selected: filter, onChange: onFilter }), [tasks, projects, filter, onFilter]);
  const latest = useRef({ projects, tasks, onOpen });
  useLayoutEffect(() => {
    latest.current = { projects, tasks, onOpen };
    rowStore.publish(tasks, rowKey, rowTextValue);
  }, [projects, tasks, onOpen, rowStore]);
  const changeFolds = useCallback((next: Set<Key>) => {
    setCollapsed(next);
    const folds = [...next].flatMap(key => {
      const project = latest.current.projects.find(project => projectKey(project.id) === key);
      return project ? [project.id] : [];
    });
    writePreference('boardProjectFolds', JSON.stringify(folds));
  }, []);
  const openRow = useCallback((key: Key) => {
    const task = latest.current.tasks.find(task => rowKey(task) === key);
    if (task) latest.current.onOpen(task);
  }, []);
  const { handleSelection, containerProps } = useBoardRowEvents({
    selectionActive: selection.active, singleSelected,
    onSelectionChange: selection.onSelectionChange, onActivate: openRow,
  });
  return <BoardRowStoreContext value={rowStore}><GoalFilterContext value={goalFilterValue}><StatusGroupContext value={groupContext}><BoardFocus><div
    ref={boardRef} {...containerProps}>
    {selection.bar}
    {groupExec.resultNode}
    {grouping && <div className="board-chips"><RunningChips tasks={filtered.filter(task => ['running', 'paused'].includes(taskStatus(task)))} value={chip} onChange={onChip} /></div>}
    <StatusDataTable scopeRevision={scopeRevision} widthKey="board" room="task"
      saved={address.project ? savedColumns : savedAllProjectColumns} label={t('Task 보드')} columns={columns} items={items}
      collapsedKeys={collapsed} onCollapsedChange={changeFolds} rowText={rowStore.rowText}
      selectionMode={selection.active ? 'multiple' : 'single'} selectionBehavior={selection.active ? 'toggle' : 'replace'}
      selectedKeys={selection.active ? selection.selectedKeys : singleSelected}
      onSelectionChange={handleSelection} onRowAction={selection.active ? undefined : openRow}
      defaultSortDescriptor={defaultSort} />
    {groupExec.dialog}
  </div></BoardFocus></StatusGroupContext></GoalFilterContext></BoardRowStoreContext>;
}

function useBoardColumns({ address, onOpen }: StatusBoardProps): TableColumn<RowSlot>[] {
  const listHref = boardHref(address, address.boardView ?? 'status');
  const allProjects = !address.project;
  return useMemo(() => [
    ...(allProjects ? [{
      id: 'project', label: t('프로젝트'), minWidth: 100, width: 140, maxWidth: 140, kind: 'meta' as const,
      sortValue: (slot: RowSlot) => slot.sortProject, render: (slot: RowSlot) => <SlotProjectCell slot={slot} />,
    }] : []),
    { id: 'goal', label: 'Goal', minWidth: 140, width: 230, maxWidth: 230, kind: 'meta',
      sortValue: slot => slot.sortGoal, headerActions: <GoalFilterSlot />,
      render: slot => <SlotGoalCell slot={slot} /> },
    { id: 'task', label: 'Task', minWidth: 160, kind: 'title', rowHeader: true,
      sortValue: slot => slot.sortSeq, render: slot => <SlotTaskCell slot={slot} listHref={listHref} onOpen={onOpen} /> },
    { id: 'stage', label: t('진행'), minWidth: 140, width: 260, kind: 'meta',
      render: slot => <SlotProgressCell slot={slot} /> },
    { id: 'actions', label: t('동작'), minWidth: 80, kind: 'actions',
      render: slot => <SlotRowActions slot={slot} onOpen={onOpen} /> },
  ], [allProjects, listHref, onOpen]);
}

function statusGroups(
  tasks: readonly BoardRow[], prefixes: ReadonlyMap<string, string>,
  chip: string, onChip?: (chip: string) => void, project = '',
): StructuralGroup[] {
  return ['running', 'blocked', 'pending'].flatMap(status => {
    const rows = tasks.filter(task => taskStatus(task) === status || status === 'running' && taskStatus(task) === 'paused');
    if (!rows.length) return [];
    const paused = status === 'running' ? rows.filter(task => taskStatus(task) === 'paused').length : 0;
    const label = statusName(status);
    return [{
      type: 'group', id: encodeURIComponent(JSON.stringify(['status', project, status])), label, count: rows.length,
      structuralKey: `${langCode}|${label}|${rows.length}|${paused}|${status === 'running' ? chip : ''}|${Boolean(onChip)}`,
      leading: <StatusIndicator status={status as 'running' | 'blocked' | 'pending'} label="" />,
      actions: status === 'running' || status === 'pending'
        ? <StatusGroupActions status={status} project={project} withChips={Boolean(onChip)} /> : undefined,
      rows: rows.filter(task => status !== 'running' || !chip || taskStatus(task) === chip).map(task => toTableRow(task, prefixes)),
    }];
  });
}
