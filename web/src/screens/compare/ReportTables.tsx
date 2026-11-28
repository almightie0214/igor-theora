import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { DataTable, SectionHeader } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Popover } from '../../parts/surfaces';
import { processText, statusName } from '../../shell/names';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import type { Arm, Pair, PairCell, Report, Role, Summary } from './types';

export const valueText = (value: unknown) => value == null ? '—' : String(value);
export const roleText = (role?: Role | null): string => role?.model
  ? [role, ...(role.fallback ?? [])].map(item => [item.provider + '/' + item.model, item.effort, item.service_tier].filter(Boolean).join(' · ')).join(' → ') : '—';
export function CompareTable<T>({ name, label, columns, rows, room = columns[0].id, rowId }: {
  name: string; label: string; columns: readonly TableColumn<T>[]; rows: readonly T[]; room?: string; rowId: (row: T) => string | number;
}) {
  return <DataTable label={label} widthKey={name} columns={columns} room={room} saved={columns.map(col => col.id).filter(id => id !== room)}
    memory={name === 'compare-pairs' ? 'page' : 'local'} items={rows.map(row => ({ id: rowId(row), value: row, textValue: String(rowId(row)) }))}
    emptyState={<p>—</p>} />;
}
const textColumn = <T,>(id: string, label: string, text: (row: T) => string): TableColumn<T> => ({
  id, label, minWidth: 96, render: text, sortValue: text,
});
function numericColumns(fields: readonly (readonly [string, string])[]): TableColumn<Summary>[] {
  return fields.map(([id, label]) => ({ id, label, minWidth: 96, kind: 'number',
    render: row => valueText(row[id]), sortValue: row => typeof row[id] === 'number' ? row[id] : undefined }));
}
function CacheUnavailable() {
  const note = t('수치별 제공 여부 미확인');
  return <Popover title={note} trigger={<SmallLabelButton aria-label={note}>—</SmallLabelButton>}>
    <p>{note}</p>
  </Popover>;
}
function summaryColumns() {
  return [textColumn<Summary>('arm', 'arm', row => row.arm), ...numericColumns([
    ['n', t('시도')], ['passed', 'passed'], ['grade_passed', t('심판 pass')], ['grade_blocking', t('심판 blocking')],
    ['r1_passed', 'r1 PASS'], ['rounds_mean', t('라운드 평균')], ['questions', t('질문')],
  ]), textColumn<Summary>('outcomes', t('실패 종류'), row => Object.entries(row.outcomes ?? {}).map(([key, n]) => `${key}: ${n}`).join(' · ') || '—'),
  ...numericColumns([['findings', 'findings']]),
  { ...textColumn<Summary>('cause', t('원인 미해결'), row => `${valueText(row.cause_unresolved)}/${valueText(row.cause_total)}`),
    sortValue: (row: Summary) => typeof row.cause_unresolved === 'number' ? row.cause_unresolved : undefined }];
}
function costColumns(): TableColumn<Summary>[] {
  return [textColumn<Summary>('arm', 'arm', row => row.arm), ...numericColumns([
    ['implement_uncached', 'impl uncached'], ['implement_output', 'impl output'], ['review_uncached', 'review uncached'],
    ['review_output', 'review output'], ['other_uncached', 'other uncached'], ['other_output', 'other output'],
  ]), { id: 'cache_rate', label: t('캐시 히트'), minWidth: 96, render: () => <CacheUnavailable /> }, ...numericColumns([
    ['implement_mean_min', t('구현 평균') + ' (min)'], ['review_mean_min', t('리뷰 평균') + ' (min)'], ['gate_mean_min', t('gate 평균') + ' (min)'],
    ['wall_mean_min', t('wall 평균') + ' (min)'], ['lanes', 'lane'], ['lines_median', t('변경 줄 중앙값')],
    ['grade_uncached', t('심판 uncached')], ['grade_output', t('심판 output')],
  ])];
}
export const taskLink = (key: string, project: string) => `/task/${key}?source=${encodeURIComponent(project)}`;
function PairResult({ cell, goal, project }: { cell?: PairCell; goal: string; project: string }) {
  if (!cell) return <>—</>;
  const result = cell.finished ? `${cell.outcome} · ${t('심판')} ${cell.grade ? `${cell.grade} (${valueText(cell.grade_blocking)})` : '—'} · ${processText(cell.attempt, cell.rounds)} · ${valueText(cell.tokens)} ${t('토큰')} · ${cell.wall_min == null ? '—' : cell.wall_min.toFixed(1)}m` : '';
  return <a href={taskLink(`${goal}/${cell.task}`, project)}>
    {cell.finished ? result : <><StatusIndicator status={cell.status} label={statusName(cell.status)} /> · {processText(cell.attempt, cell.rounds)}</>}
    {(cell.attempt > 1 || cell.execution > 1 || !cell.finished) && <> · {t('실행 {0}', cell.execution)}</>}
    {!!cell.questions && <> · {t('질문 {0}', cell.questions)}</>}
  </a>;
}
export function ReportTables({ data, project, projects = [] }: { data: Report; project: string; projects?: readonly ProjectPrefix[] }) {
  const arms: TableColumn<Arm>[] = [textColumn('name', 'arm', row => row.name), textColumn('implement', t('구현'), row => roleText(row.implementer)),
    textColumn('reviewer', t('리뷰어'), row => roleText(row.reviewer)), textColumn('without', t('뺀 도구'), row => row.without?.join(', ') || '—'),
    textColumn('contracts', t('계약'), row => row.contracts || '—')];
  const paired = [textColumn<Summary>('arm', 'arm', row => row.arm), ...numericColumns([
    ['n', t('쌍')], ['better', t('우세')], ['equal', t('같음')], ['worse', t('열세')], ['rounds_delta', t('round 차')],
    ['wall_delta', t('wall 차') + ' (min)'], ['tokens_delta', t('토큰 차')], ['token_ratio', t('토큰 비율')],
  ])];
  const pairs: TableColumn<Pair>[] = [{ id: 'pair', label: t('쌍'), minWidth: 64, kind: 'number', render: row => row.pair, sortValue: row => row.pair },
    { id: 'task', label: 'Task', minWidth: 200, render: row => <a href={taskLink(row.source, project)}>
      {row.source_seq ? [`${goalLabel({ project, id: row.source.split('/')[0], seq: row.source_seq.goal }, projects)}/T-${row.source_seq.task}`, row.source_title].filter(Boolean).join(' | ') : row.source_title || ''}</a>, sortValue: row => row.source },
    ...data.arms.map(arm => ({ id: `arm-${arm.name}`, label: arm.name, minWidth: 200,
      render: (row: Pair) => <PairResult cell={row.arms[arm.name]} goal={data.goal} project={project} />,
      sortValue: (row: Pair) => row.arms[arm.name]?.outcome ?? row.arms[arm.name]?.status }))];
  const section = (title: string, content: ReactNode) => <section><SectionHeader title={title} />{content}</section>;
  return <>
    {section(t('arm 구성'), <CompareTable name="compare-arms" label={t('arm 구성')} columns={arms} rows={data.arms} rowId={row => row.name} />)}
    {section(t('arm 요약'), <CompareTable name="compare-summary" label={t('비교 arm 요약')} columns={summaryColumns()} rows={data.summary} rowId={row => row.arm} />)}
    {section(t('비용 · 시간'), <CompareTable name="compare-cost" label={t('비용 · 시간')} columns={costColumns()} rows={data.summary} rowId={row => row.arm} />)}
    {section(t('쌍 비교'), <CompareTable name="compare-paired" label={t('쌍 비교')} columns={paired} rows={data.paired} rowId={row => row.arm} />)}
    {section(t('쌍 결과'), <CompareTable name="compare-pairs" label={t('비교 쌍 결과')} columns={pairs} rows={data.pairs} room="task" rowId={row => row.pair} />)}
  </>;
}
