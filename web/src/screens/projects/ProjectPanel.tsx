import { useState } from 'react';
import { t } from '../../app/language';
import { useConsoleData, useFinishedHeads } from '../../data';
import { Button, SmallLabelButton, StatusIndicator, Tabs } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import { progress, statusName } from '../../shell/names';
import { goalLabel } from '../board/model';
import { issueURL } from './model';
import type { Goal, ProjectView } from './model';

export function ReadText({ text }: { text: string }) {
  const [expanded, setExpanded] = useState(false);
  return <Button className="project-read" aria-expanded={expanded} onPress={() => setExpanded(!expanded)}><span title={text}>{text}</span></Button>;
}
function GoalIssue({ goal, project }: { goal: Goal; project: ProjectView }) {
  const repo = project.snapshot?.project?.repo, link = issueURL(goal, typeof repo === 'string' ? repo : undefined);
  return <>
    {!!goal.issue && (link ? <a href={link} target="_blank" rel="noopener noreferrer">issue #{goal.issue}</a> : <span>issue #{goal.issue}</span>)}
    {!!goal.issue_close_failed && <span className="project-warning">{t('⚠️ {0} | {1}: main 병합됨, issue #{2}을 닫지 못함 — 직접 닫아 주세요',
      goalLabel({ project: project.id, id: goal.id, seq: goal.seq }, [project]), goal.title ?? '', goal.issue_close_failed)}</span>}
  </>;
}
function ProjectGoals({ project, active }: { project: ProjectView; active: boolean }) {
  const heads = useFinishedHeads(project.id, true, active), store = useConsoleData();
  const goals = [...project.snapshot?.goals ?? [], ...heads.rows ?? []] as Goal[];
  const label = (goal: Goal) => [goalLabel({ project: project.id, id: goal.id, seq: goal.seq }, [project]), goal.title].filter(Boolean).join(' | ');
  const waiting = !!project.snapshot?.finished?.goals && !heads.rows;
  return <>
    <DataTable label={t('목표')} widthKey="project-goals" room="goal" saved={['status', 'progress']}
      columns={[
        { id: 'goal', label: t('목표'), minWidth: 240, rowHeader: true, sortValue: goal => goal.seq ?? 0,
          render: goal => <span className="project-goal-line"><a href={`/goal/${encodeURIComponent(goal.id)}?project=${encodeURIComponent(project.id)}`}>{label(goal)}</a>
            {goal.summary && <ReadText text={goal.summary} />}</span> },
        { id: 'status', label: t('상태'), minWidth: 120, sortValue: goal => statusName(goal.status ?? ''),
          render: goal => <span className="project-goal-state"><StatusIndicator status={(goal.status ?? 'pending') as Status} /><GoalIssue goal={goal} project={project} /></span> },
        { id: 'progress', label: t('진행'), minWidth: 130, kind: 'number', sortValue: goal => goal.total ? (goal.done ?? 0) / goal.total : 0,
          render: goal => progress(goal.total ?? 0, goal.done ?? 0) },
      ]} items={goals.map(goal => ({ id: goal.id, textValue: label(goal), value: goal }))}
      emptyState={waiting ? t('불러오는 중…') : t('등록된 Goal이 없습니다.')} />
    {heads.loading && <p role="status">{t('불러오는 중…')}</p>}
    {heads.error && <Callout kind="error">{t('불러오지 못함 — 다시 펼치세요')} · {heads.error.message}
      <SmallLabelButton onPress={() => { void store.finished.load(project.id, true); }}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {!waiting && !goals.length && <a href={`/?project=${encodeURIComponent(project.id)}`}>{t('Goal 추가')}</a>}
  </>;
}
function Overview({ project }: { project: ProjectView }) {
  return <dl className="project-overview">
    <dt>{t('경로')}</dt><dd>{project.path || '—'}</dd>
    <dt>{t('Goal 접두')}</dt><dd>{project.prefix || 'G'}</dd>
    <dt>{t('병합 브랜치')}</dt><dd>{project.branch || '—'}</dd>
    <dt>{t('설정 파일')}</dt><dd>{project.path}/.theora/config/theora.json</dd>
  </dl>;
}
export function ProjectPanel({ project }: { project: ProjectView }) {
  const [tab, setTab] = useState('goals');
  if (project.error) return <Callout kind="error">{project.error}</Callout>;
  return <Tabs label={t('프로젝트')} selectedKey={tab} onSelectionChange={key => setTab(String(key))} items={[
    { id: 'goals', label: t('목표'), content: <ProjectGoals project={project} active={tab === 'goals'} /> },
    { id: 'overview', label: t('개요'), content: <Overview project={project} /> },
  ]} />;
}
