import { t } from '../../../app/language';
import { resolveChartSelection, usageChartKey } from './chartMath';
import { usageIntervalReason, usageMeasureText, usageNumber, usageTokenKeys, usageTokenNames } from './format';
import type { UsageAggregate, UsageAnalysisData, UsageChartSelection, UsageProviderInfo, UsageRelationInterval, UsageResolvedSelection } from './types';
import { ExactTime, formatNodes, UsageRateRead } from './UsageReads';

export function ChartPeriod({ data }: { readonly data: UsageAnalysisData }) {
  return <p className="usage-subtext"><ExactTime at={data.from} /> – <ExactTime at={data.to} /> · {data.zone}</p>;
}
function TokenLines({ aggregate }: { readonly aggregate: Pick<UsageAggregate, 'tokens' | 'coverage'> }) {
  const names = usageTokenNames();
  return usageTokenKeys.map(key => <p key={key}>{names[key]}: {usageMeasureText(aggregate.tokens[key], aggregate.coverage.total)}</p>);
}
function AggregateLines({ aggregate }: { readonly aggregate: UsageAggregate }) {
  return <><TokenLines aggregate={aggregate} />
    <div>{t('캐시 히트')} <UsageRateRead placeKey="selection:hit" aggregate={aggregate} rateKey="hit" /></div>
    <div>{t('평균 재사용')} <UsageRateRead placeKey="selection:reuse" aggregate={aggregate} rateKey="reuse" /></div></>;
}
function IntervalDetail({ interval }: { readonly interval: UsageRelationInterval }) {
  return <>
    <p>{formatNodes(t('구간 ({0}, {1}]', '{0}', '{1}'), <ExactTime at={interval.from} />, <ExactTime at={interval.to} />)} · {t('두 관측 사이 {0}초', usageNumber(interval.seconds))}</p>
    <p>{usageNumber(interval.from_used)}% – {usageNumber(interval.to_used)}% · {usageNumber(interval.delta)}%p · {usageIntervalReason(interval.reason)}</p>
    <p>{formatNodes(t('리셋 {0}', '{0}'), <ExactTime at={interval.from_reset} />)} – <ExactTime at={interval.to_reset} /></p>
    <p>{t('선택된 Theora 입력+출력')}: {usageMeasureText(interval.tokens.input_output, interval.coverage.total)}</p>
    <TokenLines aggregate={interval} /><p>{t('비율')}: {usageNumber(interval.ratio)} %p / {t('토큰')}</p>
    <p>{t('같은 구간의 관측이며 작업별 인과 비용이 아닙니다.')}</p>
  </>;
}
function SelectionBody({ data, selection }: { readonly data: UsageAnalysisData; readonly selection: UsageResolvedSelection }) {
  if (selection.kind === 'series') return <><p>{t('버킷 시작 {0}', selection.point.at)} · {data.zone}</p>
    <ChartPeriod data={data} /><AggregateLines aggregate={selection.point} /></>;
  if (selection.kind === 'share') return <><p>{selection.name}</p><ChartPeriod data={data} /><AggregateLines aggregate={selection.row} /></>;
  return <><p>{selection.title}</p><p>{t('적용 모델: {0}', selection.modelScope)}</p>
    {selection.kind === 'relation' ? <IntervalDetail interval={selection.interval} /> : <p>
      <ExactTime at={selection.observation.at} /> · {usageNumber(selection.window.used_percent)}% · {formatNodes(t('리셋 {0}', '{0}'), <ExactTime at={selection.window.resets_at} />)}
    </p>}</>;
}
export function SelectionDetail({ data, selected, providers }: {
  readonly data: UsageAnalysisData; readonly selected?: UsageChartSelection | null; readonly providers?: readonly UsageProviderInfo[];
}) {
  const selection = resolveChartSelection(data, selected, providers);
  return selection && <section className="usage-selection" aria-live="polite"><h3>{t('선택 상세')}</h3>
    <p>{t('원본 키')} <code>{usageChartKey(selection.key)}</code></p><SelectionBody data={data} selection={selection} /></section>;
}
