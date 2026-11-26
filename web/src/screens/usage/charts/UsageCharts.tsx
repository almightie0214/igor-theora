import type { ReactNode } from 'react';
import { t } from '../../../app/language';
import { SmallLabelButton } from '../../../parts/controls';
import { buildCacheChart, buildQuotaChart, buildRelationChart, buildShareChart, buildTokenChart, resolveChartSelection, usageChartKey, usageRelationKey } from './chartMath';
import { ChartMarks, ChartPicks, ChartReads, chartPress, guardChartInput } from './ChartInput';
import type { PicksProps } from './ChartInput';
import { usageDimensions, usageIntervalReason, usageNumber } from './format';
import { ChartPeriod, SelectionDetail } from './SelectionDetail';
import { ExactTime } from './UsageReads';
import type { UsageAnalysisData, UsageProviderInfo, UsageRateMetric, UsageRelation } from './types';
import type { UsageChartsProps } from './props';
import './usage-charts.css';

type ChartProps = Omit<PicksProps, 'items'> & { readonly data: UsageAnalysisData };
function ChartSVG({ label, xLabel, yLabel, max = 1, scrollKey, children }: {
  readonly label: string; readonly xLabel: string; readonly yLabel: string; readonly max?: number; readonly scrollKey?: string; readonly children: ReactNode;
}) {
  return <div className="usage-chart-scroll" data-usage-scroll={scrollKey}><svg className="usage-chart" viewBox="0 0 640 196" role="group" aria-label={label}>
    <path className="usage-axis" d="M40 20V164H616" /><text x={4} y={20}>{usageNumber(max)}</text><text x={20} y={164}>0</text>
    {children}<text x={40} y={188}>{xLabel}</text><text x={40} y={12}>{yLabel}</text>
  </svg></div>;
}
function ChartLegend({ items }: { readonly items: readonly (readonly [string, string])[] }) {
  return <div className="usage-chart-legend">{items.map(([cls, label]) => <span key={cls}>
    <svg viewBox="0 0 16 16" aria-hidden="true"><rect className={cls} x={2} y={2} width={12} height={12} /></svg>{label}
  </span>)}</div>;
}
function TokenChart({ data, ...picks }: ChartProps) {
  const { max, items } = buildTokenChart(data);
  const marks = items.map(item => ({ ...item, shape: <>
    {item.rects.map((rect, index) => <rect key={index} {...rect} />)}<circle className="usage-marker" cx={item.pos} cy={164} r={4} />
  </> }));
  return <section data-usage-chart="tokens"><h3>{t('사용 추이')}</h3>
    <p className="usage-subtext">{t('확인된 입력 구성 · 미확인 기록은 상세에서 읽습니다.')}</p>
    <ChartLegend items={[
      ['usage-uncached', t('비캐시 입력')], ['usage-cached', t('캐시 읽기')], ['usage-output', t('출력')], ['usage-unknown', t('기록 토큰')],
    ]} />
    <ChartSVG label={t('기록 토큰')} xLabel={t('시간축')} yLabel={t('기록 토큰')} max={max} scrollKey="chart:tokens"><ChartMarks items={marks} {...picks} /></ChartSVG>
    <ChartPeriod data={data} /><ChartReads placeKey="chart:tokens" items={items} {...picks} />
  </section>;
}
function ShareChart({ data, providers, ...picks }: ChartProps & { readonly providers?: readonly UsageProviderInfo[] }) {
  const { height, items } = buildShareChart(data, providers);
  const marks = items.map(item => ({ ...item, shape: <>
    <text x={4} y={item.y}>{item.shortName}</text><rect className="usage-unknown" x={300} y={item.y - 16} width={item.barWidth} height={20} />
    <text x={304} y={item.y}>{item.summaryText}</text>
  </> }));
  return <section data-usage-chart="share"><h3>{t('비중')}</h3>
    <p className="usage-subtext">{t('집계 기준: {0}', usageDimensions()[data.by] || data.by)} · {t('기록 토큰')} · {t('전체 입력')} + {t('출력')}</p>
    <div className="usage-chart-scroll" data-usage-scroll="chart:share"><svg className="usage-chart" viewBox={`0 0 640 ${height}`} role="group" aria-label={t('비중')}>
      <ChartMarks items={marks} {...picks} />
    </svg></div><ChartReads placeKey="chart:share" items={items} {...picks} />
  </section>;
}
function CacheChart({ data, hiddenRates, onToggleRate, ...picks }: ChartProps & {
  readonly hiddenRates: readonly UsageRateMetric[]; readonly onToggleRate?: UsageChartsProps['onToggleRate'];
}) {
  const items = buildCacheChart(data, hiddenRates);
  const marks = items.map(item => ({ ...item, shape: item.metric === 'hit'
    ? <circle className="usage-hit" cx={item.pos} cy={item.y} r={5} />
    : <rect className="usage-reuse-point" x={item.pos - 5} y={item.y - 5} width={10} height={10} /> }));
  return <section data-usage-chart="cache"><h3>{t('캐시 추이')}</h3><div className="usage-chart-tools">
    {(['hit', 'reuse'] as const).map(metric => <SmallLabelButton key={metric} data-usage-rate={metric}
      aria-pressed={!hiddenRates.includes(metric)} onPress={chartPress(() => onToggleRate?.(metric))}>
      {metric === 'hit' ? t('캐시 히트') : t('평균 재사용')}
    </SmallLabelButton>)}
  </div><ChartLegend items={[[ 'usage-hit', t('캐시 히트') ], [ 'usage-reuse-point', t('평균 재사용') ]]} />
    <ChartSVG label={t('캐시 추이')} xLabel={t('시간축')} yLabel={t('비율 (%)')} max={100} scrollKey="chart:cache"><ChartMarks items={marks} {...picks} /></ChartSVG>
    <ChartPeriod data={data} /><ChartReads placeKey="chart:cache" items={items} {...picks} />
  </section>;
}
function QuotaChart({ data, relation, ...picks }: ChartProps & { readonly relation: UsageRelation }) {
  const { title, max, segments, items } = buildQuotaChart(data, relation);
  const key = `chart:quota:${usageChartKey([relation.account_key, relation.label])}`;
  const marks = items.map(item => ({ ...item, shape: <circle className="usage-marker" cx={item.cx} cy={item.cy} r={5} /> }));
  return <section data-usage-chart="quota"><h3>{title}</h3>
    <p className="usage-subtext">{usageIntervalReason(relation.cycle?.reason ?? '')} · <ExactTime at={relation.cycle?.start} /> – <ExactTime at={relation.cycle?.end} /></p>
    <ChartSVG label={title} xLabel={t('시간축')} yLabel={t('계정 전체 사용률 (%)')} max={max} scrollKey={key}>
      {segments.map(segment => <line key={segment.id} className="usage-quota-line" x1={segment.x1} y1={segment.y1} x2={segment.x2} y2={segment.y2} />)}
      <ChartMarks items={marks} {...picks} />
    </ChartSVG><ChartPeriod data={data} /><ChartReads placeKey={key} items={items} {...picks} />
  </section>;
}
function RelationChart({ data, relation, ...picks }: ChartProps & { readonly relation: UsageRelation }) {
  const { title, summary, maxX, maxY, items, excluded } = buildRelationChart(data, relation);
  const key = `chart:relation:${usageChartKey([relation.account_key, relation.label])}`;
  const marks = items.map(item => ({ ...item, shape: <circle className="usage-marker" cx={item.cx} cy={item.cy} r={5} /> }));
  const excludedItems = excluded.map(interval => ({ key: usageRelationKey(relation, interval),
    label: `${interval.from} – ${interval.to} · ${usageIntervalReason(interval.reason)}` }));
  return <section data-usage-chart="relation"><h3>{t('소모 관계')} · {title}</h3><p>{summary}</p>
    <p className="usage-subtext">{t('선택된 Theora 입력+출력')} (0 – {usageNumber(maxX)}) · {t('같은 구간의 관측이며 작업별 인과 비용이 아닙니다.')}</p>
    <ChartSVG label={t('소모 관계')} xLabel={t('선택된 Theora 입력+출력')} yLabel={t('계정 전체 한도 변화 (%p)')} max={maxY} scrollKey={key}>
      <ChartMarks items={marks} {...picks} />
    </ChartSVG><ChartReads placeKey={key} items={items} {...picks} /><ChartPicks className="usage-excluded" scrollKey={`${key}:excluded`} items={excludedItems} {...picks} />
  </section>;
}
export function UsageCharts({ data, view, providers, onSelect, onToggleRate }: UsageChartsProps) {
  const hasTokens = data.available && data.total && Boolean(data.series?.length || data.rows?.length);
  const relations = data.home_available ? data.relations ?? [] : [];
  const selection = resolveChartSelection(data, view?.selected, providers);
  const picks = { selectedId: selection ? usageChartKey(selection.key) : '', onSelect };
  return <section className="usage-charts" onKeyDownCapture={guardChartInput} onKeyUpCapture={guardChartInput}>
    <p className="usage-subtext">{t('확인된 관측 구간만 연결하며 마지막 관측 이후는 연장하지 않습니다.')}</p>
    <div className="usage-chart-grid"><div className="usage-chart-column">
      {hasTokens ? <TokenChart data={data} {...picks} /> : <p>{t('그래프에 표시할 자료가 없습니다.')}</p>}
      {relations.map(relation => <QuotaChart key={usageChartKey([relation.account_key, relation.label])} data={data} relation={relation} {...picks} />)}
    </div><div className="usage-chart-column">
      {hasTokens && <><ShareChart data={data} providers={providers} {...picks} />
        <CacheChart data={data} hiddenRates={view?.hiddenRates ?? []} onToggleRate={onToggleRate} {...picks} /></>}
      {relations.map(relation => <RelationChart key={usageChartKey([relation.account_key, relation.label])} data={data} relation={relation} {...picks} />)}
    </div></div><SelectionDetail data={data} selected={view?.selected} providers={providers} />
  </section>;
}
