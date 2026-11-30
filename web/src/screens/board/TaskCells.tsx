import { memo } from 'react';
import { Link } from 'react-aria-components';
import { t } from '../../app/language';
import { isCurrentTabClick, useNavigate } from '../../app/navigation';
import { IconButton, SmallLabelButton } from '../../parts/controls';
import { Menu } from '../../parts/surfaces';
import { TaskExecutionControls } from '../detail/ExecutionControls';
import type { Task } from '../detail/types';
import { statusName } from '../../shell/names';
import { goalLabel, taskAnswerWaiting, taskLabel, taskStatus } from './model';
import type { BoardTask, Project } from './model';

export type BoardRow = BoardTask & Task & { hint: string; goalLabel: string };
export const ProjectCell = memo(function ProjectCell({ task }: { task: BoardRow }) {
  const name = task.project_name || task.project;
  return <span className="board-project" data-user title={name}>{name}</span>;
});
export const GoalCell = memo(function GoalCell({ task }: { task: BoardRow }) {
  const project = task.project_name || task.project;
  const goalTitle = task.goal_title || '';
  return <span className="board-goal"><Link href={`/goal/${encodeURIComponent(task.goal)}?project=${encodeURIComponent(task.project)}`}
    aria-label={[project, task.goalLabel, goalTitle].filter(Boolean).join(' · ')}>
    <span title={project}>{task.goalLabel}</span></Link><span title={goalTitle}>{goalTitle}</span></span>;
});
export const TaskCell = memo(function TaskCell({ task, href, onOpen }: {
  task: BoardRow; href: string; onOpen?: (task: BoardTask) => void;
}) {
  return <span className="board-task" data-board-key={JSON.stringify([task.project, task.goal, task.id])} data-running={taskStatus(task) === 'running'}>
    <span>{taskLabel(task)}</span>
    <Link href={href} onClick={event => {
      if (!onOpen || !isCurrentTabClick(event)) return;
      event.preventDefault();
      event.stopPropagation();
      onOpen(task);
    }}>{task.title}</Link>
    <span className="board-sr">{statusName(taskStatus(task))}</span>
  </span>;
});
export const ProgressCell = memo(function ProgressCell({ task }: { task: BoardRow }) {
  const chat = taskAnswerWaiting(task) && task.human_questions?.at(-1)?.chat;
  return <span className="board-progress"><span title={task.hint}>{task.hint}</span>{chat &&
    <Link className="board-chat" href={`/design/${chat}?project=${encodeURIComponent(task.project)}`}>{t('Goal 대화')}</Link>}</span>;
});
export const RowActions = memo(function RowActions({ task, onOpen }: {
  task: BoardRow; onOpen: (task: BoardTask) => void;
}) {
  const navigate = useNavigate();
  const taskPrefix = taskLabel(task) || task.title;
  const goalItem = [task.goalLabel, task.goal_title].filter(Boolean).join(' | ');
  return <span className="board-row-actions" onPointerDown={event => event.stopPropagation()}
    onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}><TaskExecutionControls task={task} compact />
    <Menu label={[taskPrefix, t('동작')].filter(Boolean).join(' · ')} trigger={<IconButton size="small" icon="more" label={[taskPrefix, t('더 보기')].filter(Boolean).join(' · ')} />}
      items={[{ id: 'open', label: t('상세') }, { id: 'goal', label: goalItem || 'Goal' }]}
      onAction={key => { if (key === 'open') onOpen(task); else navigate(`/goal/${encodeURIComponent(task.goal)}?project=${encodeURIComponent(task.project)}`); }} />
  </span>;
});
export function RunningChips({ tasks, value, onChange }: {
  tasks: readonly BoardTask[]; value: string; onChange: (value: string) => void;
}) {
  const paused = tasks.filter(task => taskStatus(task) === 'paused').length;
  if (!paused && !value) return null;
  return <>{['running', 'paused'].map(status => <SmallLabelButton key={status} aria-pressed={status === value}
    onPress={() => onChange(status === value ? '' : status)}>
    {statusName(status)} {status === 'paused' ? paused : tasks.length - paused}
  </SmallLabelButton>)}</>;
}
export function boardRows(tasks: readonly BoardTask[], projects: readonly Project[]): BoardRow[] {
  return tasks.map(task => ({ ...task, title: task.title ?? '', hint: '',
    goalLabel: goalLabel({ project: task.project, id: task.goal, seq: task.goal_seq }, projects) })) as BoardRow[];
}
