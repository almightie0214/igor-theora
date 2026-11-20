import { t } from '../../app/language';
import { useSource } from '../../data';
import type { Row } from '../../data';
import { mergeRows } from '../../data/merge';
import { Callout } from '../../parts/surfaces';
import { Icon } from '../../parts/controls';
import { useGoalDetail } from '../detail/useTaskDetail';
import type { GoalDetail, TaskRow } from '../detail/useTaskDetail';
import { ItemStatus } from './GoalList';
import { GoalActions } from './GoalActions';
import { Questions } from './Questions';
import { TaskList } from './TaskList';
import type { DesignDetail } from './details';
import type { WorkspaceItem, WorkspaceTarget } from './types';
import { targetKey } from './types';

type GoalTarget = Extract<WorkspaceTarget, { kind: 'goal' }>;
function taskRows(rows: readonly Row[], target: GoalTarget): TaskRow[] {
  return rows.map(row => ({ ...row, project: target.project, goal: target.goal,
    human_questions: row.human_questions ?? [], pending_inputs: row.pending_inputs ?? [] })) as TaskRow[];
}
function goalProgress(head?: Row, item?: WorkspaceItem) {
  return typeof head?.done === 'number' && typeof head.total === 'number'
    ? { done: head.done, total: head.total } : item?.progress;
}
function goalView(target: GoalTarget, head?: Row, item?: WorkspaceItem): WorkspaceItem {
  const progress = goalProgress(head, item);
  return { key: targetKey(target), target, title: String(head?.title ?? item?.title ?? target.goal),
    seq: head?.seq ?? item?.seq, fresh: !!head, reasons: item?.reasons ?? [], notices: item?.notices ?? [],
    status: typeof head?.status === 'string' ? head.status : undefined, progress };
}
function GoalHead({ view, target, tasks, goal, loading }: { view: WorkspaceItem; target: GoalTarget; tasks: readonly TaskRow[];
  goal?: GoalDetail; loading: boolean }) {
  return <><header className="workspace-pane-head"><span>{view.seq ? `G-${view.seq}` : target.goal}</span>
    <ItemStatus item={view} /><h1 data-user>{view.title}</h1>
    {loading && <span role="status" aria-label={t('Goal 불러오는 중…')}><Icon name="spinner" className="control-spin" /></span>}
    <GoalActions target={target} goal={goal} status={view.status} tasks={tasks} />
  </header><div className="workspace-progress-count">{view.progress ? <>
    <progress aria-label={t('Goal 진행률')} value={view.progress.done} max={view.progress.total || 1} />
    <span>{t('{0}/{1} Task', view.progress.done, view.progress.total)}</span>
  </> : <span>{t('미확인')}</span>}</div></>;
}
export function ProgressPane({ target, item, detail, onChat, active }: {
  target: GoalTarget; item?: WorkspaceItem; detail?: DesignDetail; onChat: () => void; active: boolean;
}) {
  const source = useSource(target.project);
  const read = useGoalDetail({ project: target.project, id: target.goal }, { active: active && !!target.project });
  const rows = mergeRows(source?.tasks ?? [], source?.graph_tasks ?? []).filter(task => task.goal === target.goal);
  const tasks = taskRows(read.data?.tasks ?? rows, target);
  const head = source?.goals?.find(goal => goal.id === target.goal) ?? read.data ?? item?.goal;
  const view = goalView(target, head, item);
  return <section className="workspace-progress" aria-label={t('Goal 진행')} aria-busy={read.loading}>
    <GoalHead view={view} target={target} goal={read.data} tasks={tasks} loading={read.loading} />
    {read.error && <Callout kind="error">{t('Goal을 불러오지 못했습니다. 탭을 다시 선택하세요.')} · {read.error.message}</Callout>}
    <Questions owner={targetKey(target)} tasks={tasks} detail={detail} onChat={onChat} />
    <TaskList owner={targetKey(target)} tasks={tasks} project={target.project} goal={target.goal} active={active} />
  </section>;
}
