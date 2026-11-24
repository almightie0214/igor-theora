import { useCallback, useEffect, useState } from 'react';
import { t } from '../../app/language';
import { useAddress } from '../../app/navigation';
import { taskDetailHref } from '../detail/navigation';
import { useDataSelector, useTaskLog } from '../../data';
import type { LogEvent } from '../../data';
import { SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { taskHint } from '../board/model';
import { TaskExecutionControls } from '../detail/ExecutionControls';
import { TaskCompose } from '../detail/TaskCompose';
import { TimeTag } from '../../parts/controls';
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
function ExpandedTask({ task, now, active, expanded }: { task: TaskRow; now: number; active: boolean; expanded: boolean }) {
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
      <TimeTag at={typeof task.started_at === 'string' ? task.started_at : undefined} now={now} />
    </div>
  </div>;
}
export function TaskList({ owner, tasks, project, goal, active }: { owner: string; tasks: readonly TaskRow[]; project: string; goal: string; active: boolean }) {
  const [expanded, setExpanded] = useState<{ owner: string; id: string }>({ owner, id: '' });
  const executionControl = useDataSelector(useCallback(
    state => state.sources[project]?.execution as ExecutionControl | undefined,
    [project],
  ));
  const now = useVisibleNow(active), address = useAddress();
  const current = expanded.owner === owner ? expanded.id : '';
  const ordered: TaskRow[] = dependencyOrder(tasks).map(task => ({ ...task, project, goal, execution_control: executionControl }));
  return <ul className="workspace-tasks" aria-label="Task">
    {!tasks.length && <li>{t('Task가 없습니다.')}</li>}
    {ordered.map(task => <li key={task.id}>
      <div className="workspace-task-row"><StatusIndicator status={taskStatus(task)} />
        <a href={taskDetailHref(task, address)}>{taskLabel(task, false)}</a>
        <SmallLabelButton className="workspace-task-toggle" aria-expanded={current === task.id}
          onPress={() => setExpanded({ owner, id: current === task.id ? '' : task.id })}>{task.title}</SmallLabelButton>
        {task.status === 'done' ? <TimeTag at={typeof task.completed_at === 'string' ? task.completed_at : undefined} now={now} />
          : <span className="workspace-meta">{taskHint(task)}</span>}
      </div>
      <ExpandedTask task={task} now={now} active={active} expanded={current === task.id} />
    </li>)}
  </ul>;
}
