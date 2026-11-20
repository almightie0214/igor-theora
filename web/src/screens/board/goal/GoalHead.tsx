import { Link } from 'react-aria-components';
import { t } from '../../../app/language';
import { StatusIndicator } from '../../../parts/controls';
import type { Status } from '../../../parts/controls/Status';
import { BulkExecutionControls } from '../../detail/ExecutionControls';
import type { ExecutionControl } from '../../detail/types';
import { ended } from './model';
import { goalLabel } from '../model';
import type { BoardGoal, Project } from '../model';

export function GoalTitle({ goal, goals, projects }: { goal: BoardGoal; goals: readonly BoardGoal[]; projects: readonly Project[] }) {
  const waits = goal.waits_for as readonly { goal: string; seq?: number; kind: string }[] | undefined;
  return <div className="goal-board-title" title={goal.title}>
    <Link href={`/goal/${encodeURIComponent(goal.id)}?project=${encodeURIComponent(goal.project)}`}>{goal.title || goal.id}</Link>
    <span className="goal-board-meta">{waits?.map(wait => {
      const head = goals.find(item => item.project === goal.project && item.id === wait.goal)
        ?? { id: wait.goal, project: goal.project, seq: wait.seq };
      return <span key={`${wait.kind}:${wait.goal}`}>{wait.kind === 'dep' ? t('선행') : t('파일 대기')} {goalLabel(head, projects)}</span>;
    })}{Number(goal.priority) > 0 && <span>{t('우선 {0}', Number(goal.priority))}</span>}
      <span>{t('전체 {0} / 완료 {1}', goal.total ?? 0, goal.done ?? 0)}</span>
    </span>
  </div>;
}
export function GoalStatus({ goal }: { goal: BoardGoal }) {
  return <StatusIndicator status={goal.status as Status} />;
}
export function GoalActions({ goal, name, selected }: { goal: BoardGoal; name: string; selected: boolean }) {
  if (ended(goal) || goal.id.startsWith('theora-')) return null;
  const execution = goal.execution as ExecutionControl | undefined;
  return <BulkExecutionControls compact name={name} next={selected ? 'stop' : 'start'}
    target={{ project: goal.project, goal: goal.id, execution_scope: 'goal', execution_control: execution }} />;
}
