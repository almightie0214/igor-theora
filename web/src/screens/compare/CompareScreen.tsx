import { useEffect, useState } from 'react';
import type { ScreenProps } from '../../app/route';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { projectPath, useApi, useDataSelector, usePanelRevision } from '../../data';
import { reconcile } from '../../data/merge';
import { useHeaderProjects } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { IconButton, SmallLabelButton, StatusIndicator, TimeTag } from '../../parts/controls';
import { Callout, ConfirmDialog } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { progress } from '../../shell/names';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { useRead } from '../workspace/useRead';
import type { ReadState } from '../workspace/types';
import { CreateComparison } from './CreateComparison';
import { ReportTables, roleText, valueText } from './ReportTables';
import type { Comparison, Counts, Report } from './types';
import './compare.css';

function checked<T extends object>(next: T, previous?: T): T & { checkedAt: string } {
  return { ...reconcile(previous, next), checkedAt: new Date().toISOString() };
}
function Progress({ counts }: { counts: Counts }) {
  return <>{progress(counts.total, counts.done)}{!!counts.running && <> · <StatusIndicator status="running" /> {counts.running}</>}</>;
}
function CompareList({ rows, project, projects, now }: { rows: readonly Comparison[]; project: string; projects: readonly ProjectPrefix[]; now: number }) {
  const navigate = useNavigate();
  const label = (row: Comparison) => [goalLabel({ project, id: row.goal, seq: row.goal_seq }, projects), row.title].filter(Boolean).join(' · ');
  const columns: TableColumn<Comparison>[] = [
    { id: 'compare', label: t('비교'), minWidth: 160, render: row => <a href={projectPath('/compare/report/' + row.goal, project)}>{label(row)}</a>, sortValue: row => row.goal_seq ?? row.goal },
    { id: 'arms', label: 'arm', minWidth: 160, render: row => row.arms.map(arm => `${arm.name} ${arm.provider}/${arm.model}`).join(' · '),
      sortValue: row => row.arms.map(arm => arm.name).join(' ') },
    { id: 'pairs', label: t('쌍'), kind: 'number', minWidth: 64, render: row => row.pairs, sortValue: row => row.pairs },
    { id: 'progress', label: t('진행'), minWidth: 160, render: row => <Progress counts={row.tasks} />,
      sortValue: row => row.tasks.total ? row.tasks.done / row.tasks.total : 0 },
    { id: 'result', label: t('결과'), minWidth: 160, render: row => row.summary.map(item => `${item.arm} ${item.passed}/${item.n} · ${t('심판 pass')} ${valueText(item.grade_passed)}`).join(' · '),
      sortValue: row => row.summary.map(item => item.passed).join(' ') },
    { id: 'created', label: t('시각'), minWidth: 120, render: row => <TimeTag at={row.created_at} now={now} />, sortValue: row => row.created_at },
  ];
  return <DataTable label={t('비교 목록')} widthKey="compare-list" columns={columns} room="arms" saved={['compare', 'pairs', 'progress', 'result', 'created']}
    onRowAction={goal => navigate(projectPath('/compare/report/' + goal, project))}
    items={rows.map(row => ({ id: row.goal, value: row, textValue: label(row) }))} emptyState={<p>{t('비교가 없습니다.')}</p>} />;
}
function GoalControl({ data, project }: { data: Report; project: string }) {
  const api = useApi(), [pending, setPending] = useState<{ target: boolean; data: Report } | null>(null);
  if (pending && pending.data !== data && pending.target === data.stopped) setPending(null);
  const busy = !!pending;
  const action = data.stopped ? 'start' : 'stop', label = data.stopped ? t('시작') : t('일시정지');
  return <ConfirmDialog title={label} confirmLabel={label}
    description={t('{0} 의 미완료 Task 전체를 {1}할까요?{2}', data.title || data.goal, label, action === 'start' ? t(' 필요한 미완료 선행 Task도 함께 시작합니다.') : '')}
    trigger={<IconButton label={busy ? (pending.target ? t('일시정지 중…') : t('시작 중…')) : label}
      icon={data.stopped ? 'play' : 'pause'} isBusy={busy} />}
    onConfirm={async () => {
      if (busy) return;
      setPending({ target: !data.stopped, data });
      try { await api.post('/run/goal', { goal: data.goal, action }, { project }); }
      catch (error) { setPending(null); throw error; }
    }} />;
}
function ReportView({ data, project, projects, now }: { data: Report; project: string; projects: readonly ProjectPrefix[]; now: number }) {
  return <>
    <div className="compare-row"><a href={projectPath('/compare', project)}>{t('비교 목록')}</a>
      <a href={projectPath('/goal/' + data.goal, project)}>{goalLabel({ project, id: data.goal, seq: data.goal_seq }, projects)}</a><h2>{data.title || data.goal}</h2></div>
    <div className="compare-row"><span>{t('심판')}: {roleText(data.grader)}</span><span>{t('쌍 {0}', data.pairs_total)}</span>
      <Progress counts={data.tasks} /><TimeTag at={data.created_at} now={now} />
      <a href={projectPath('/api/compare/report/' + data.goal, project)} target="_blank" rel="noopener noreferrer">JSON</a>
      <GoalControl data={data} project={project} /></div>
    <ReportTables data={data} project={project} projects={projects} />
  </>;
}
type CompareData = ({ compares: readonly Comparison[] } | Report) & { checkedAt?: string };
function ReadStatus({ read, now, retry }: { read?: ReadState<CompareData>; now: number; retry: () => void }) {
  const data = read?.data;
  return <>
    {(!read || !data && !read.error) && <p role="status">{t('불러오는 중…')}</p>}
    {read?.phase === 'refreshing' && <p role="status">{t('새로고침 중')}</p>}
    {read?.error && <Callout kind="error">{t('조회 실패')}: {read.error}
      {data?.checkedAt && <span>{t('마지막 확인 {0}', '')} <TimeTag at={data.checkedAt} now={now} /></span>}
      <SmallLabelButton onPress={retry}>{t('다시 시도')}</SmallLabelButton></Callout>}
  </>;
}
function CompareContent({ read, report, project, projects, now, retry }: {
  read?: ReadState<CompareData>; report: string; project: string; projects: readonly ProjectPrefix[]; now: number; retry: () => void;
}) {
  const data = read?.data;
  const titles = data && 'compares' in data ? data.compares.map(row => row.title) : [];
  return <div className="compare-screen">
    {!report && <HeaderTools create={<CreateComparison project={project} projects={projects} titles={titles} />} />}
    <ReadStatus {...{ read, now, retry }} />
    {data && ('compares' in data ? <CompareList rows={data.compares} project={project} projects={projects} now={now} /> : <ReportView data={data} project={project} projects={projects} now={now} />)}
  </div>;
}
export function CompareScreen({ address }: ScreenProps) {
  const current = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const projects = useHeaderProjects().projects as readonly ProjectPrefix[];
  const project = address.project || current, report = address.reportId;
  const revision = usePanelRevision(project, ['tasks', 'goals', 'runs', 'usage', 'task_edges']);
  const [retry, setRetry] = useState(0), [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [visible]);
  const read = useRead<CompareData>(project ? [{ key: 'compare', project,
    path: report ? '/api/compare/report/' + report : '/api/compare', revision: revision + ':' + retry }] : [], visible, checked).compare;
  return <CompareContent {...{ read, report, project, projects, now }} retry={() => setRetry(retry + 1)} />;
}
