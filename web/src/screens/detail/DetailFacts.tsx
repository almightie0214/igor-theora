import { useState } from 'react';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import { useHeaderProjects, useProjectPrefix } from '../../header/HeaderServices';
import { Button, IconButton, StatusIndicator } from '../../parts/controls';
import { goalLabel } from '../board/model';
import { TaskExecutionControls } from './ExecutionControls';
import { processText, taskLabel, taskStatus } from './labels';
import { TimeTag } from '../../parts/controls';
import type { OverviewTask } from './OverviewTab';
import type { DetailTaskRef } from './tabs';

export type DetailPanelControls = {
  readonly overlay: boolean;
  readonly canExpand: boolean;
  readonly expanded: boolean;
  readonly onExpand: () => void;
};

type DetailFactsProps = {
  taskRef: DetailTaskRef | null;
  task?: OverviewTask;
  now: number;
  mobile: boolean;
  panel?: DetailPanelControls;
  onDismiss: () => void;
};

type ContextLine = { project: string; goalNumber: string; goalTitle: string; full: string };

function TaskHeading({ title, mobile, focusable }: { title: string; mobile: boolean; focusable?: boolean }) {
  const [expanded, setExpanded] = useState(false);
  return <h2 tabIndex={focusable ? -1 : undefined} data-layout-focus={focusable ? 'panel-title' : undefined}>
    {mobile ? (
      <Button className="detail-title" aria-expanded={expanded} onPress={() => setExpanded(!expanded)}>
        <span data-user="">{title}</span>
      </Button>
    ) : (
      <span className="detail-title" data-user="" title={title}>{title}</span>
    )}
  </h2>;
}

function stringField(record: Record<string, unknown> | undefined, key: string, fallback = ''): string {
  const value = record?.[key];
  return typeof value === 'string' && value ? value : fallback;
}

function buildContext(
  projectId: string,
  project: string,
  goalId: string,
  goalSeq: number | undefined,
  goalTitle: string,
  prefix: string,
): ContextLine | null {
  if (!goalId) return null;
  const goalNumber = goalLabel({ project: projectId, id: goalId, seq: goalSeq }, [{ id: projectId, prefix }]);
  return { project, goalNumber, goalTitle, full: [project, goalNumber, goalTitle].filter(Boolean).join(' · ') };
}

function contextFor(
  taskRef: DetailTaskRef | null,
  task: OverviewTask | undefined,
  sourceProject: Record<string, unknown> | undefined,
  registeredName: string,
  prefix: string,
): ContextLine | null {
  const owner = task ?? taskRef;
  if (!owner || !owner.goal) return null;
  const project = (task && task.project_name) || registeredName || stringField(sourceProject, 'name') || owner.project;
  const goalTitle = task ? (task.goal_title ?? '') : '';
  return buildContext(owner.project, project, owner.goal, task?.goal_seq, goalTitle, prefix);
}

function resolveFacts(
  taskRef: DetailTaskRef | null,
  task: OverviewTask | undefined,
  sourceProject: Record<string, unknown> | undefined,
  registeredName: string,
  prefix: string,
) {
  const title = task ? (task.title || taskLabel(task)) : (taskRef?.task ?? t('Task 상세'));
  const idLabel = task ? taskLabel(task, false) : '';
  const context = contextFor(taskRef, task, sourceProject, registeredName, prefix);
  const headingKey = taskRef ? `${taskRef.project}/${taskRef.goal}/${taskRef.task}` : 'none';
  return { title, idLabel, context, headingKey };
}

function DetailDone({ task, now }: { task: OverviewTask; now: number }) {
  if (task.status !== 'done') return null;
  const commit = task.merged_commit ?? '';
  const updatedAt = typeof task.updated_at === 'string' ? task.updated_at : undefined;
  return <p className="detail-done">
    <span className="detail-mono" title={commit}>Commit {commit.slice(0, 12) || '—'}</span>{' '}
    <span>{t('완료')} <TimeTag at={updatedAt} now={now} /></span>
  </p>;
}

function DetailMeta({ context, task, now }: { context: ContextLine | null; task?: OverviewTask; now: number }) {
  return <div className="detail-meta">
    {context && <div className="detail-context" data-user="">
      <span className="detail-path" title={context.full}>
        {context.project && <>{context.project} · </>}
        <span className="detail-mono">{context.goalNumber}</span>
        {context.goalTitle && <> · {context.goalTitle}</>}
      </span>
    </div>}
    {task && <div className="detail-state">
      <StatusIndicator status={taskStatus(task)} appearance="tag" />
      <span>{processText(task.attempt, task.round)}</span>
    </div>}
    {task && <DetailDone task={task} now={now} />}
  </div>;
}

function DetailToolbar({ task, panel, compact, onDismiss }: {
  task?: OverviewTask; panel?: DetailPanelControls; compact: boolean; onDismiss: () => void;
}) {
  return <div className="detail-toolbar">
    {task && <div className="detail-actions"><TaskExecutionControls task={task} /></div>}
    {panel?.canExpand && <IconButton icon={panel.expanded ? 'collapse' : 'expand'}
      label={panel.expanded ? t('축소') : t('확대')} onPress={panel.onExpand} data-layout-focus="panel-expand" />}
    {!compact && <IconButton className="detail-close" icon="x" label={t('닫기')} onPress={onDismiss}
      data-layout-focus={panel ? 'panel-dismiss' : undefined} />}
  </div>;
}

export function DetailFacts({ taskRef, task, now, mobile, panel, onDismiss }: DetailFactsProps) {
  const projectId = task ? task.project : (taskRef ? taskRef.project : '');
  const registeredName = useHeaderProjects().projects.find(project => project.id === projectId)?.name ?? '';
  const prefix = useProjectPrefix(projectId);
  const sourceProject = useDataSelector(state => state.sources[projectId]?.project);
  const { title, idLabel, context, headingKey } = resolveFacts(taskRef, task, sourceProject, registeredName, prefix);
  const compact = mobile || Boolean(panel && !panel.canExpand);

  return <header className="detail-head">
    <div className="detail-facts" data-compact={compact ? 'true' : undefined}>
      {compact && <IconButton className="detail-back" icon="reply" label={t('뒤로')} onPress={onDismiss}
        data-layout-focus={panel ? 'panel-dismiss' : undefined} />}
      <div className="detail-title-line">
        <TaskHeading key={headingKey} title={title} mobile={compact} focusable={Boolean(panel)} />
        {idLabel && <span className="detail-id" data-user="">{idLabel}</span>}
      </div>
      <DetailToolbar task={task} panel={panel} compact={compact} onDismiss={onDismiss} />
      <DetailMeta context={context} task={task} now={now} />
    </div>
  </header>;
}
