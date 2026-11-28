import { useCallback } from 'react';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import type { Row } from '../../data';
import { Icon } from '../../parts/controls';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import type { GoalDetail, TaskRow } from '../detail/useTaskDetail';
import type { GoalTasks } from '../chat/useGoalTasks';
import { GoalReadError } from '../chat/GoalReadError';
import { ItemStatus } from './GoalList';
import { GoalActions } from './GoalActions';
import { Questions } from './Questions';
import { TaskList } from './TaskList';
import type { DesignDetail } from './details';
import type { WorkspaceItem, WorkspaceTarget } from './types';
import { targetKey } from './types';

type GoalTarget = Extract<WorkspaceTarget, { kind: 'goal' }>;
function goalProgress(head?: Row, item?: WorkspaceItem) {
  return typeof head?.done === 'number' && typeof head.total === 'number'
    ? { done: head.done, total: head.total } : item?.progress;
}
function goalView(target: GoalTarget, head?: Row, item?: WorkspaceItem): WorkspaceItem {
  const progress = goalProgress(head, item);
  return { key: targetKey(target), target, title: String(head?.title ?? item?.title ?? ''),
    seq: head?.seq ?? item?.seq, fresh: !!head, reasons: item?.reasons ?? [], notices: item?.notices ?? [],
    status: typeof head?.status === 'string' ? head.status : undefined, progress };
}
function GoalHead({ view, target, projects, tasks, goal, compare, loading }: { view: WorkspaceItem; target: GoalTarget;
  projects: readonly ProjectPrefix[]; tasks: readonly TaskRow[]; goal?: GoalDetail; compare?: boolean; loading: boolean }) {
  const label = goalLabel({ project: target.project, id: target.goal, seq: view.seq }, projects);
  return <><header className="workspace-pane-head"><span>{label}</span>
    <ItemStatus item={view} /><h1 data-user>{view.title}</h1>
    {loading && <span role="status" aria-label={t('Goal 불러오는 중…')}><Icon name="spinner" className="control-spin" /></span>}
    <GoalActions target={target} goal={goal} compare={compare} label={label} status={view.status} tasks={tasks} />
  </header><div className="workspace-progress-count">{view.progress ? <>
    <progress aria-label={t('Goal 진행률')} value={view.progress.done} max={view.progress.total || 1} />
    <span>{t('{0}/{1} Task', view.progress.done, view.progress.total)}</span>
  </> : <span>{t('미확인')}</span>}</div></>;
}
export function ProgressPane({ target, projects, item, detail, goalTasks, onChat, active }: {
  target: GoalTarget; projects: readonly ProjectPrefix[]; item?: WorkspaceItem; detail?: DesignDetail; goalTasks: GoalTasks;
  onChat: (questionSeq: number) => void; active: boolean;
}) {
  const { read, tasks } = goalTasks;
  const liveHead = useDataSelector(useCallback(
    state => state.sources[target.project]?.goals?.find(goal => goal.id === target.goal),
    [target.project, target.goal],
  ));
  const head = liveHead ?? read.data ?? item?.goal;
  const view = goalView(target, head, item);
  return <section className="workspace-progress" aria-label={t('Goal 진행')} aria-busy={read.loading}>
    <GoalHead view={view} target={target} projects={projects} goal={read.data} compare={head?.compare === true} tasks={tasks} loading={read.loading} />
    <GoalReadError goalTasks={goalTasks} />
    <Questions owner={targetKey(target)} tasks={tasks} detail={detail} onChat={onChat} />
    <TaskList owner={targetKey(target)} tasks={tasks} project={target.project} goal={target.goal} projects={projects} active={active} />
  </section>;
}
