import { Step, Stepper } from '@astryxdesign/core/Stepper';
import { t } from '../../app/language';
import type { TaskRow } from '../detail/useTaskDetail';
import { answerable } from './model';

const done = (task: TaskRow) => task.status === 'done';

/** 등록된 Goal은 설계 대화와 독립 검토를 지난 것이다. 그 뒤는 Task 상태로 가린다:
 *  일반 Task가 남았으면 Task 실행(2), Goal 최종 검토 Task만 남았으면 최종 검토(3),
 *  Task는 다 끝났는데 Goal이 아직 끝나지 않았으면 착륙(4), Goal이 끝났으면 모든 단계 완료(5). */
export function goalStage(status: string | undefined, tasks: readonly TaskRow[]) {
  if (status === 'done') return 5;
  const open = tasks.filter(task => !task.closed);
  if (!open.length) return 2;
  const work = open.filter(task => !task.goal_review), review = open.filter(task => task.goal_review);
  if (!work.every(done)) return 2;
  return review.every(done) ? 4 : 3;
}

export function GoalStages({ status, tasks, note }: {
  status?: string; tasks: readonly TaskRow[];
  /** 지금 단계 아래의 짧은 글(목록의 오른쪽 글과 같다: 질문, 실패 처리, 1/5 등). */
  note?: string;
}) {
  const active = goalStage(status, tasks);
  const asking = tasks.some(task => answerable(task) && task.human_questions.length > 0);
  const tone = status === 'blocked' ? 'error' : asking ? 'warning' : undefined;
  const labels = [t('설계 대화'), t('독립 검토'), t('Task 실행'), t('최종 검토'), t('착륙')];
  return (
    <Stepper activeStep={active} label={t('Goal 단계')} density="compact">
      {labels.map((label, step) => (
        <Step key={step} step={step} label={label}
          description={step === active ? note || undefined : undefined}
          status={step === active ? tone : undefined} />
      ))}
    </Stepper>
  );
}
