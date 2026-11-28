import { Link, Tooltip, TooltipTrigger } from 'react-aria-components';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { Button, Icon, StatusIndicator, TimeTag } from '../../parts/controls';
import type { WidthColumn } from '../../parts/table/widths';
import { goalLabel, taskLabel } from '../board/model';
import { goalHref } from './types';
import type { DonePage, Group, SortField, Task } from './types';

export type ColumnSpec = WidthColumn & { sort?: SortField; kind?: 'id' | 'title' | 'number' | 'meta'; rowHeader?: boolean };
export function columnsFor(grouped: boolean): readonly ColumnSpec[] {
  const columns: ColumnSpec[] = [{ id: 'goal', label: grouped ? 'ID' : 'Goal', minWidth: grouped ? 100 : 160,
    width: grouped ? 120 : 240, kind: 'id', sort: 'goal' }];
  if (!grouped) columns.push({ id: 'id', label: 'ID', minWidth: 64, width: 80, kind: 'id' });
  return [...columns,
    { id: 'task', label: t('제목'), minWidth: 200, kind: 'title', rowHeader: true, sort: 'task' },
    { id: 'attempt', label: t('시도'), minWidth: 64, width: 80, kind: 'number', sort: 'attempt' },
    { id: 'commit', label: 'Commit', minWidth: 120, width: 140, kind: 'id' },
    { id: 'completed', label: t('완료'), minWidth: 120, width: 140, kind: 'meta', sort: 'completed' }];
}
function GoalLink({ project, goal, seq, title, data }: {
  project: string; goal: string; seq?: number; title?: string; data: DonePage;
}) {
  const name = data.projects.find(item => item.id === project)?.name ?? project;
  const number = goalLabel({ project, id: goal, seq }, data.projects);
  return <TooltipTrigger delay={300} closeDelay={0}><Link href={goalHref(goal, project)} className="history-goal-link"
    aria-label={`${number} · ${name}`}>{number}{title && <span className="history-clip">{title}</span>}</Link>
    <Tooltip className="control-tooltip" placement="top" offset={6}>{name}</Tooltip></TooltipTrigger>;
}
export function groupCells(group: Group, data: DonePage, expanded: boolean, toggle: () => void, now: number): Record<string, ReactNode> {
  const label = goalLabel({ project: group.project, id: group.goal, seq: group.goal_seq }, data.projects);
  return {
    goal: <div className="history-inline"><Button className="table-group-toggle" aria-expanded={expanded}
      aria-label={[label, group.goal_title].filter(Boolean).join(' | ')} onPress={toggle}><Icon name="down" className={expanded ? '' : 'table-closed'} /></Button>
      <GoalLink project={group.project} goal={group.goal} seq={group.goal_seq} data={data} /></div>,
    task: <div className="history-inline"><span className="history-clip" title={group.goal_title}>{group.goal_title}</span>
      {group.closed && <StatusIndicator status="closed" />}</div>,
    attempt: group.attempts, commit: '—',
    completed: group.goal_status === 'done' ? <TimeTag at={group.completed_at} now={now} />
      : <span aria-label={t('전체 {0} / 완료 {1}', group.goal_total, group.goal_done)}>{group.goal_done}/{group.goal_total}</span>,
  };
}
export function taskCells(task: Task, data: DonePage, grouped: boolean, now: number): Record<string, ReactNode> {
  const number = taskLabel(task);
  return {
    goal: grouped ? number : <div className="history-inline"><GoalLink project={task.project} goal={task.goal}
      seq={task.goal_seq} title={task.goal_title} data={data} />{task.closed && <StatusIndicator status="closed" />}</div>,
    id: number, task: <span className="history-clip">{task.title}</span>, attempt: task.attempt ?? '—',
    commit: <span title={task.merged_commit}>{task.merged_commit?.slice(0, 12) || '—'}</span>,
    completed: <TimeTag at={task.updated_at} now={now} />,
  };
}
