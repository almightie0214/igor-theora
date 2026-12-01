import { useCallback, useMemo, useState } from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import type { BadgeVariant } from '@astryxdesign/core/Badge';
import { Card } from '@astryxdesign/core/Card';
import { Code } from '@astryxdesign/core/Code';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import { Table, pixel, proportional, useTableGroupedRows } from '@astryxdesign/core/Table';
import type { TableColumn, TablePlugin } from '@astryxdesign/core/Table';
import { t } from '../../app/language';
import { useAddress } from '../../app/navigation';
import { taskDetailHref } from '../detail/navigation';
import { useDataSelector, useTaskLog } from '../../data';
import type { LogEvent } from '../../data';
import { TimeTag, statusLabel } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useMedia } from '../../shell/environment';
import { taskHint, taskIndex } from '../board/model';
import type { BoardTask, ProjectPrefix } from '../board/model';
import { TaskExecutionControls } from '../detail/ExecutionControls';
import { TaskCompose } from '../detail/TaskCompose';
import { stageName, taskLabel, taskStatus } from '../detail/labels';
import type { ExecutionControl } from '../detail/types';
import type { TaskRow } from '../detail/useTaskDetail';
import { useHistoryClock } from '../history/query';

/** Stable dependency order, with server sequence deciding otherwise independent Tasks. */
export function dependencyOrder(tasks: readonly TaskRow[]) {
  const remaining = [...tasks].sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
  const result: TaskRow[] = [];
  while (remaining.length) {
    const index = remaining.findIndex(task => !(task.deps as readonly string[] | undefined)?.some(dep =>
      remaining.some(other => other.id === dep || `${other.goal}/${other.id}` === dep)));
    result.push(...remaining.splice(Math.max(0, index), 1));
  }
  return result;
}
function useVisibleNow(active: boolean) {
  // Shared clock refreshes on re-entry, so Tasks finished while hidden never read as "N분 후".
  return useHistoryClock(useDataSelector(state => state.visible) && active);
}
function RecentLog({ task, active }: { task: TaskRow; active: boolean }) {
  const visible = useDataSelector(state => state.visible);
  const log = useTaskLog({ project: task.project, goal: task.goal, task: task.id }, visible && active);
  const events: (LogEvent & { run: number })[] = log.runs.flatMap(run => run.events.map(event => ({ ...event, run: run.run }))).slice(-5);
  return <div className="workspace-recent-log" role="region" aria-label={t('최근 로그')} tabIndex={0}>
    {log.loading && <p role="status">{t('불러오는 중…')}</p>}
    {log.error && <Callout kind="error">{log.error.message}</Callout>}
    {events.map(event => <details key={`${event.run}/${event.seq}`}>
      <summary data-user>{String(event.label ?? event.kind ?? event.seq)} · {String(event.text ?? '')}</summary>
      <pre data-user>{String(event.text ?? event.body ?? '')}</pre>
    </details>)}
  </div>;
}
function ExpandedTask({ task, active, expanded }: { task: TaskRow; active: boolean; expanded: boolean }) {
  const href = taskDetailHref(task, useAddress());
  return <div className="workspace-task-expanded" hidden={!expanded} inert={!expanded}>
    <ol className="workspace-stages" aria-label={t('Task 단계')}>
      {['prepare', 'implement', 'capture', 'review', 'gate', 'merge'].map(stage => <li key={stage}
        aria-current={task.stage === stage ? 'step' : undefined}>{stageName(stage)}</li>)}
    </ol>
    <p data-user>{task.title}</p>
    <RecentLog task={task} active={active && expanded} />
    <div className="workspace-task-actions"><a href={href}>{t('로그 전체')}</a>
      <details><summary>{t('지시 보내기')}</summary><TaskCompose task={task} /></details><TaskExecutionControls task={task} />
    </div>
  </div>;
}
/** 한 줄의 자료. 묶음 줄은 Astryx가 끼워 넣는 가짜 줄이라 task가 비어 있다. */
type TaskLine = { id: string; group: string; task: TaskRow } & Record<string, unknown>;

/** 선행이 없으면 1차, 선행이 있으면 가장 늦은 선행의 다음 차수다. Goal 최종 검토 Task는 따로 묶으므로 0이다. */
export function taskDepths(ordered: readonly TaskRow[]) {
  const level = new Map<string, number>();
  return ordered.map(task => {
    if (task.goal_review) return 0;
    const deps = (task.deps as readonly string[] | undefined) ?? [];
    const depth = 1 + Math.max(0, ...deps.map(dep => level.get(dep) ?? level.get(dep.slice(dep.lastIndexOf('/') + 1)) ?? 0));
    level.set(task.id, depth);
    return depth;
  });
}

const statusBadges: Partial<Record<string, BadgeVariant>> = { done: 'success', blocked: 'error' };

/** 실행 중은 깜박이는 점과 글자, 답을 기다리면 주황 알약, 나머지는 상태 알약이다. */
function TaskStatusCell({ task }: { task: TaskRow }) {
  const status = taskStatus(task);
  if (status === 'running') {
    return <span className="workspace-group-status"><StatusDot variant="accent" label={statusLabel(status)} isPulsing />{statusLabel(status)}</span>;
  }
  if (status !== 'done' && status !== 'closed' && task.human_questions.length > 0) return <Badge variant="warning" label={t('답 대기')} />;
  return <Badge variant={statusBadges[status] ?? 'neutral'} label={statusLabel(status)} />;
}

export function TaskList({ owner, tasks, project, goal, projects = [], active }: {
  owner: string; tasks: readonly TaskRow[]; project: string; goal: string; projects?: readonly ProjectPrefix[]; active: boolean;
}) {
  const [expanded, setExpanded] = useState<{ owner: string; id: string }>({ owner, id: '' });
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const phone = useMedia('(width < 760px)');
  const executionControl = useDataSelector(useCallback(
    state => state.sources[project]?.execution as ExecutionControl | undefined,
    [project],
  ));
  const sourceTasks = useDataSelector(useCallback(state => state.sources[project]?.tasks, [project]));
  const graphTasks = useDataSelector(useCallback(state => state.sources[project]?.graph_tasks, [project]));
  const sourceGoals = useDataSelector(useCallback(state => state.sources[project]?.goals, [project]));
  const now = useVisibleNow(active), address = useAddress();
  const current = expanded.owner === owner ? expanded.id : '';
  const ordered = useMemo<TaskRow[]>(
    () => dependencyOrder(tasks).map(task => ({ ...task, project, goal, execution_control: executionControl })),
    [tasks, project, goal, executionControl],
  );
  const index = useMemo(() => {
    const goalSeqs = new Map((sourceGoals ?? []).map(item => [item.id, item.seq]));
    const rows: BoardTask[] = [...ordered as readonly BoardTask[]];
    for (const row of [...sourceTasks ?? [], ...graphTasks ?? []]) {
      if (!row.goal) continue;
      const goalSeq = typeof row.goal_seq === 'number' ? row.goal_seq : goalSeqs.get(row.goal);
      rows.push({ ...row, project, ...(goalSeq !== undefined ? { goal_seq: goalSeq } : {}) } as BoardTask);
    }
    return taskIndex(rows);
  }, [ordered, sourceTasks, graphTasks, sourceGoals, project]);
  const lines = useMemo<TaskLine[]>(() => {
    const depths = taskDepths(ordered);
    return ordered.map((task, at) => ({ id: task.id, group: depths[at] ? t('{0}차', depths[at]) : t('Goal 검토'), task }));
  }, [ordered]);
  const grouped = useTableGroupedRows<TaskLine>({
    data: lines,
    groupBy: line => line.group,
    collapsedGroups: collapsed,
    onToggleGroup: key => setCollapsed(prev => { const next = new Set(prev); if (!next.delete(key)) next.add(key); return next; }),
    getRowKey: line => line.id,
  });
  // 펼친 내용은 줄 바로 아래 전체 폭 칸이다. 쓰던 지시 글이 남도록 접혀도 떼지 않고 숨긴다.
  const expansion = useMemo<TablePlugin<TaskLine>>(() => ({
    transformBodyRow: (props, line) => !line.task ? props : {
      ...props,
      afterRow: <>{props.afterRow}<tr className="workspace-task-panel" hidden={current !== line.id}><td colSpan={999}>
        <ExpandedTask task={line.task} active={active} expanded={current === line.id} />
      </td></tr></>,
    },
  }), [current, active]);
  const columns: TableColumn<TaskLine>[] = [
    { key: 'title', header: 'Task', width: proportional(3, { minWidth: 150 }), renderCell: ({ task }) => (
      <span className="workspace-task-cell">
        {taskLabel(task, false) && <a href={taskDetailHref(task, address)}><Code>{taskLabel(task, false)}</Code></a>}
        <button type="button" className="workspace-task-toggle" data-user="" aria-expanded={current === task.id}
          onClick={() => setExpanded({ owner, id: current === task.id ? '' : task.id })}>{task.title}</button>
      </span>
    ) },
    { key: 'status', header: t('상태'), width: pixel(96), renderCell: ({ task }) => <TaskStatusCell task={task} /> },
    // 휴대폰 폭에서는 진행 칸을 뺀다. 같은 글이 Task 상세에 있다.
    ...(phone ? [] : [{ key: 'hint', header: t('진행'), width: proportional(1, { minWidth: 110 }),
      renderCell: ({ task }: TaskLine) => task.status === 'done'
        ? <TimeTag at={typeof task.updated_at === 'string' ? task.updated_at : undefined} now={now} />
        : taskHint(task, index, projects) }]),
  ];
  return <div className="workspace-tasks"><Card>
    <Table<TaskLine> aria-label="Task" data={grouped.data} idKey={grouped.idKey} columns={columns}
      plugins={{ group: grouped.plugin, expansion }} density="compact" hasHover textOverflow="truncate"
      emptyState={<p role="status">{t('Task가 없습니다.')}</p>} />
  </Card></div>;
}
