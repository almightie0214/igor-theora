import { Link } from 'react-aria-components';
import { t } from '../../../app/language';
import { StatusIndicator } from '../../../parts/controls';
import type { Status } from '../../../parts/controls/Status';
import { BulkExecutionControls } from '../../detail/ExecutionControls';
import type { ExecutionControl } from '../../detail/types';
import { priorityEligible, usePriorities } from '../drag/Priorities';
import { GoalPriority } from '../drag/PriorityPanel';
import { goalLabel } from '../model';
import type { BoardGoal, Project } from '../model';

export function GoalTitle({ goal, goals, projects }: { goal: BoardGoal; goals: readonly BoardGoal[]; projects: readonly Project[] }) {
  const rank = usePriorities(projects, goal.project).rankOf(goal.project, goal.id);
  const waits = goal.waits_for as readonly { goal: string; seq?: number; kind: string }[] | undefined;
  return <div className="goal-board-title">
    <Link href={`/goal/${encodeURIComponent(goal.id)}?project=${encodeURIComponent(goal.project)}`}>
      <span className="goal-board-title-text">{goal.title || goal.id}</span>
    </Link>
    <span className="goal-board-meta">{waits?.map(wait => {
      const head = goals.find(item => item.project === goal.project && item.id === wait.goal)
        ?? { id: wait.goal, project: goal.project, seq: wait.seq };
      return <span key={`${wait.kind}:${wait.goal}`}>{wait.kind === 'dep' ? t('선행') : t('파일 대기')} {goalLabel(head, projects)}</span>;
    })}{rank > 0 && <span>{t('우선 {0}', rank)}</span>}
      <span>{t('전체 {0} / 완료 {1}', goal.total ?? 0, goal.done ?? 0)}</span>
    </span>
  </div>;
}
export function GoalStatus({ goal }: { goal: BoardGoal }) {
  return <StatusIndicator status={goal.status as Status} />;
}
export function GoalActions({ goal, name, selected }: { goal: BoardGoal; name: string; selected: boolean }) {
  if (!priorityEligible(goal)) return null;
  const execution = goal.execution as ExecutionControl | undefined;
  return <span className="goal-head-actions"><GoalPriority goal={goal} name={name} />
    <BulkExecutionControls compact name={name} next={selected ? 'stop' : 'start'}
      target={{ project: goal.project, goal: goal.id, execution_scope: 'goal', execution_control: execution }} />
  </span>;
}
