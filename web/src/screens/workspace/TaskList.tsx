import { useCallback, useEffect, useMemo, useState } from 'react';
import { t } from '../../app/language';
import { useAddress } from '../../app/navigation';
import { taskDetailHref } from '../detail/navigation';
import { useDataSelector, useTaskLog } from '../../data';
import type { LogEvent } from '../../data';
import { SmallLabelButton, StatusIndicator, TimeTag } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { taskHint, taskIndex } from '../board/model';
import type { BoardTask, ProjectPrefix } from '../board/model';
import { TaskExecutionControls } from '../detail/ExecutionControls';
import { TaskCompose } from '../detail/TaskCompose';
import { stageName, taskLabel, taskStatus } from '../detail/labels';
import type { ExecutionControl } from '../detail/types';
import type { TaskRow } from '../detail/useTaskDetail';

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
  const visible = useDataSelector(state => state.visible), [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!visible || !active) return;
    const timer = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(timer);
  }, [visible, active]);
  return now;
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
export function TaskList({ owner, tasks, project, goal, projects = [], active }: {
  owner: string; tasks: readonly TaskRow[]; project: string; goal: string; projects?: readonly ProjectPrefix[]; active: boolean;
}) {
  const [expanded, setExpanded] = useState<{ owner: string; id: string }>({ owner, id: '' });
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
  return <ul className="workspace-tasks" aria-label="Task">
    {!tasks.length && <li>{t('Task가 없습니다.')}</li>}
    {ordered.map(task => <li key={task.id}>
      <div className="workspace-task-row"><StatusIndicator status={taskStatus(task)} />
        <a href={taskDetailHref(task, address)}>{taskLabel(task, false)}</a>
        <SmallLabelButton className="workspace-task-toggle" aria-expanded={current === task.id}
          onPress={() => setExpanded({ owner, id: current === task.id ? '' : task.id })}>{task.title}</SmallLabelButton>
        {task.status === 'done' ? <TimeTag at={typeof task.updated_at === 'string' ? task.updated_at : undefined} now={now} />
          : <span className="workspace-meta">{taskHint(task, index, projects)}</span>}
      </div>
      <ExpandedTask task={task} active={active} expanded={current === task.id} />
    </li>)}
  </ul>;
}
