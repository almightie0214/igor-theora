import { Link } from 'react-aria-components';
import { t } from '../../../app/language';
import { StatusIndicator } from '../../../parts/controls';
import type { Status } from '../../../parts/controls/Status';
import { BulkExecutionControls, useExecution } from '../../detail/ExecutionControls';
import { bulkExecutionNext } from '../../detail/labels';
import type { ExecutionControl } from '../../detail/types';
import { priorityEligible, usePriorities } from '../drag/Priorities';
import { GoalPriority } from '../drag/PriorityPanel';
import { goalLabel } from '../model';
import type { BoardGoal, BoardTask, Project } from '../model';

export function GoalTitle({ goal, goals, projects }: { goal: BoardGoal; goals: readonly BoardGoal[]; projects: readonly Project[] }) {
  const rank = usePriorities(projects, goal.project).rankOf(goal.project, goal.id);
  const waits = goal.waits_for as readonly { goal: string; seq?: number; kind: string }[] | undefined;
  return <div className="goal-board-title">
    <Link href={`/goal/${encodeURIComponent(goal.id)}?project=${encodeURIComponent(goal.project)}`}>
      <span className="goal-board-title-text">{goal.title ?? ''}</span>
    </Link>
    <span className="goal-board-meta">{waits?.map(wait => {
      const found = goals.find(item => item.project === goal.project && item.id === wait.goal);
      const number = goalLabel({ id: wait.goal, project: goal.project, seq: found?.seq ?? wait.seq }, projects);
      const tip = [number, found?.title].filter(Boolean).join(' | ');
      const kind = wait.kind === 'dep' ? t('선행') : t('파일 대기');
      return <span key={`${wait.kind}:${wait.goal}`} title={tip || undefined}>{number ? `${kind} ${number}` : kind}</span>;
    })}{rank > 0 && <span>{t('우선 {0}', rank)}</span>}
      <span>{t('전체 {0} / 완료 {1}', goal.total ?? 0, goal.done ?? 0)}</span>
    </span>
  </div>;
}
export function GoalStatus({ goal }: { goal: BoardGoal }) {
  return <StatusIndicator status={goal.status as Status} />;
}
function EligibleGoalActions({ goal, name, tasks }: { goal: BoardGoal; name: string; tasks: readonly BoardTask[] }) {
  const owner = useExecution();
  const execution = goal.execution as ExecutionControl | undefined;
  const next = bulkExecutionNext(tasks.map(task => owner.decorate({ ...task, execution_control: execution })));
  return <span className="goal-head-actions"><GoalPriority goal={goal} name={name} />
    <BulkExecutionControls compact name={name} next={next}
      target={{ project: goal.project, goal: goal.id, compare: goal.compare, execution_scope: 'goal', execution_control: execution }} />
  </span>;
}
export function GoalActions({ goal, name, tasks }: { goal: BoardGoal; name: string; tasks: readonly BoardTask[] }) {
  if (!priorityEligible(goal)) return null;
  return <EligibleGoalActions goal={goal} name={name} tasks={tasks} />;
}
