import { useCallback } from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import { Code } from '@astryxdesign/core/Code';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import { Text } from '@astryxdesign/core/Text';
import { t } from '../../app/language';
import { useAddress } from '../../app/navigation';
import { useDataSelector } from '../../data';
import type { Row } from '../../data';
import { HeaderBarPortal, HeaderNoticePortal, useOptionalHeaderBarHost } from '../../header/HeaderTools';
import { Icon } from '../../parts/controls';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import type { GoalTasks } from '../chat/useGoalTasks';
import { GoalReadError } from '../chat/GoalReadError';
import { GoalActionControls, GoalActionDialog, GoalActionFeedback, useGoalActions } from './GoalActions';
import { projectDisplayName } from './projectExpand';
import type { GoalActionsState } from './GoalActions';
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
function GoalStatusPill({ status }: { status?: string }) {
  if (!status) return <span>{t('미확인')}</span>;
  if (status === 'running') {
    return (
      <span className="header-goal-running">
        <StatusDot variant="accent" label={t('실행 중')} isPulsing />
        <span>{t('실행 중')}</span>
      </span>
    );
  }
  const map: Record<string, { variant: 'success' | 'warning' | 'error' | 'info' | 'neutral'; label: string }> = {
    done: { variant: 'success', label: t('완료') },
    blocked: { variant: 'error', label: t('막힘') },
    warn: { variant: 'warning', label: t('경고') },
    open: { variant: 'info', label: t('열림') },
    paused: { variant: 'neutral', label: t('일시정지') },
    closed: { variant: 'neutral', label: t('닫힘') },
    pending: { variant: 'neutral', label: t('대기') },
    ready: { variant: 'neutral', label: t('대기') },
  };
  const entry = map[status] ?? { variant: 'neutral' as const, label: status };
  return <Badge variant={entry.variant} label={entry.label} />;
}
function GoalProgressCount({ view }: { view: WorkspaceItem }) {
  return <div className="workspace-progress-count">{view.progress ? <>
    <progress aria-label={t('Goal 진행률')} value={view.progress.done} max={view.progress.total || 1} />
    <span>{t('{0}/{1} Task', view.progress.done, view.progress.total)}</span>
  </> : <span>{t('미확인')}</span>}</div>;
}
function GoalHeaderContent({ label, view, loading, actions, inHeaderBar, projectName }: {
  label: string; view: WorkspaceItem; loading: boolean; actions: GoalActionsState; inHeaderBar: boolean;
  /** 전체 프로젝트를 볼 때만 상태 뒤에 붙는 프로젝트 이름. */
  projectName?: string;
}) {
  if (inHeaderBar) {
    return (
      <HeaderBarPortal>
        <Code className="header-goal-code">{label}</Code>
        <span className="header-title" role="heading" aria-level={1} data-user="">{view.title}</span>
        <span className="header-goal-status"><GoalStatusPill status={view.status} /></span>
        {projectName && <Text size="sm" color="secondary" className="header-goal-project">{projectName}</Text>}
        {loading && <span role="status" aria-label={t('Goal 불러오는 중…')}><Icon name="spinner" className="control-spin" /></span>}
        <GoalActionControls state={actions} className="header-goal-actions" />
      </HeaderBarPortal>
    );
  }
  return (
    <header className="workspace-pane-head">
      <span>{label}</span>
      <GoalStatusPill status={view.status} />
      <h1 data-user>{view.title}</h1>
      {loading && <span role="status" aria-label={t('Goal 불러오는 중…')}><Icon name="spinner" className="control-spin" /></span>}
      <GoalActionControls state={actions} />
    </header>
  );
}
export function ProgressPane({ target, projects, item, detail, goalTasks, onChat, active }: {
  target: GoalTarget; projects: readonly ProjectPrefix[]; item?: WorkspaceItem; detail?: DesignDetail; goalTasks: GoalTasks;
  onChat: (questionSeq: number) => void; active: boolean;
}) {
  const { read, tasks } = goalTasks;
  const headerBarHost = useOptionalHeaderBarHost(), address = useAddress();
  const liveHead = useDataSelector(useCallback(
    state => state.sources[target.project]?.goals?.find(goal => goal.id === target.goal),
    [target.project, target.goal],
  ));
  const head = liveHead ?? read.data ?? item?.goal;
  const view = goalView(target, head, item);
  const label = goalLabel({ project: target.project, id: target.goal, seq: view.seq }, projects);
  const actions = useGoalActions({ target, goal: read.data, compare: head?.compare === true, label, status: view.status, tasks });
  const inHeaderBar = Boolean(headerBarHost);
  const hasActionFeedback = Boolean(actions.view.execution_error || (actions.result.owner === actions.owner && actions.result.text));
  return <section className="workspace-progress" aria-label={t('Goal 진행')} aria-busy={read.loading}>
    <GoalHeaderContent label={label} view={view} loading={read.loading} actions={actions} inHeaderBar={inHeaderBar}
      projectName={address.project === '' ? projectDisplayName(target.project, projects) : undefined} />
    {inHeaderBar
      ? hasActionFeedback && <HeaderNoticePortal><GoalActionFeedback state={actions} /></HeaderNoticePortal>
      : <GoalActionFeedback state={actions} />}
    <GoalProgressCount view={view} />
    <GoalReadError goalTasks={goalTasks} />
    <Questions owner={targetKey(target)} tasks={tasks} detail={detail} onChat={onChat} />
    <TaskList owner={targetKey(target)} tasks={tasks} project={target.project} goal={target.goal} projects={projects} active={active} />
    <GoalActionDialog state={actions} target={target} goal={read.data} goalCode={label} />
  </section>;
}
