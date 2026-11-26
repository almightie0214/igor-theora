import { Fragment } from 'react';
import { t } from '../../../app/language';
import { Icon } from '../../../parts/controls';
import { DataTable } from '../../../parts/table';
import type { TableColumn } from '../../../parts/table';
import { usageChoice, usageDimensions, usageMeasureText, usageMeasureValue, usageNumber, usageRateData, usageTokenKeys, usageTokenNames } from './format';
import { dateAt, quotaCredits, quotaName, quotaWindowLabel } from './time';
import type { UsageAnalysisData, UsageProviderInfo, UsageQuota, UsageRow } from './types';
import { ExactTime, formatNodes, QuotaBar, ReadExpandButton, TimeTag, UsageRateRead, UsageRead } from './UsageReads';

export function UsageConditions({ data, providers }: { readonly data: UsageAnalysisData; readonly providers?: readonly UsageProviderInfo[] }) {
  const dimensions = usageDimensions();
  return <section className="usage-conditions" aria-label={t('적용 조건')}>
    <p>{formatNodes(t('{0} 이상 · {1} 미만 · {2}', '{0}', '{1}', data.zone), <ExactTime at={data.from} />, <ExactTime at={data.to} />)}</p>
    <p>{Object.entries(data.filters ?? {}).map(([key, values], index) => <Fragment key={key}>
      {index > 0 && ' · '}<span>{dimensions[key] || key}: {values.map(value => usageChoice(data, key, value, providers)).join(' / ')}</span>
    </Fragment>)}</p>
    <small>{t('집계 기준: {0}', dimensions[data.by] || data.by)}</small>
  </section>;
}
export function UsageReadErrors({ data }: { readonly data: UsageAnalysisData }) {
  if (!data.partial) return null;
  const sourceName = (id: string) => id === 'registry' ? t('프로젝트 목록')
    : id === 'home' ? t('계정 한도') : data.sources?.find(source => source.id === id)?.name || id;
  return <aside className="usage-errors" role="alert"><p><Icon name="alert" />{t('일부 자료를 읽지 못했습니다.')}</p>
    <ul>{data.errors?.map((error, index) => <li key={`${error.source}-${index}`}>
      {t('출처 {0}: {1}', sourceName(error.source), error.source === 'home'
        ? t('계정 한도 자료를 읽지 못했습니다.') : t('사용량 자료를 읽지 못했습니다.'))}
    </li>)}</ul>
  </aside>;
}
export function UsageSummary({ data }: { readonly data: UsageAnalysisData }) {
  const total = data.total;
  if (!total) return null;
  const count = total.coverage.total, names = usageTokenNames();
  return <section aria-label={t('사용량')} className="usage-summary"><dl>
    {(['input', 'uncached', 'output'] as const).map(key => <div key={key}><dt>{names[key]}</dt><dd>
      <UsageRead placeKey={`summary:${key}`} value={usageMeasureValue(total.tokens[key], count)} text={usageMeasureText(total.tokens[key], count)} />
    </dd></div>)}
    <div><dt>{t('캐시 히트')}</dt><dd><UsageRateRead placeKey="summary:hit" aggregate={total} rateKey="hit" /></dd></div>
  </dl><div>{t('평균 재사용')} <UsageRateRead placeKey="summary:reuse" aggregate={total} rateKey="reuse" /></div>
    <small>{t('기록 요청/시도')} {usageNumber(count)} · {t('같은 조건의 기록 토큰이며 계정 한도의 작업별 인과 비용이 아닙니다.')}</small>
  </section>;
}
function UsageQuotaRow({ quota, index, now }: { readonly quota: UsageQuota; readonly index: number; readonly now: number }) {
  const windows = quota.windows ?? [];
  const credits = quota.credits == null ? '' : String(quota.credits).trim();
  const fallback = credits ? t('잔액 {0}', quota.kind === 'api_key' ? quotaCredits(quota.credits) : quota.credits)
    : quota.kind === 'api_key' ? t('API 크레딧') : t('한도 정보 없음');
  return <div className="usage-quota-row"><strong>{t('계정 {0}', index + 1)}</strong><div className="usage-quota-use">
    {quota.kind !== 'api_key' && windows.length ? windows.map(window => <QuotaBar key={window.label} window={window} now={now} placeKey={`quota-bar:${quota.provider}:${index}:${window.label}`} />) : fallback}
  </div><UsageRead placeKey={`quota:${quota.provider}:${index}`} value={t('정확한 읽기')} text={<>
    {quota.provider} · {quota.plan} · {formatNodes(t('마지막 확인 {0}', '{0}'), <TimeTag at={quota.observed_at} now={now} />)} · <ExactTime at={quota.observed_at} />
    {windows.map(window => <Fragment key={window.label}><br />{quotaWindowLabel(window)} · {usageNumber(window.used_percent)}% · {formatNodes(t('리셋 {0}', '{0}'), <ExactTime at={window.resets_at} />)}</Fragment>)}
  </>} />{quota.error && <p role="alert">{quotaName(quota.error)} · <ExactTime at={quota.error_at} /></p>}</div>;
}
export function UsageQuotas({ data }: { readonly data: UsageAnalysisData }) {
  const now = dateAt(data.as_of)?.getTime() ?? NaN;
  return <section className="usage-quotas"><h3>{t('현재 계정 한도')}</h3>
    <p className="usage-subtext">{t('계정 전체의 최신 관측이며 선택한 Theora 토큰과 범위가 다릅니다.')}</p>
    {!data.home_available ? <p role="alert">{t('계정 한도 자료를 읽지 못했습니다.')}</p> : <>
      {data.quotas?.length ? data.quotas.map((quota, index) => <UsageQuotaRow key={quota.provider} quota={quota} index={index} now={now} />)
        : <p>{t('수집된 계정 한도가 없습니다.')}</p>}
      <small>{dateAt(data.collected_since) ? formatNodes(t('수집 시작 {0}', '{0}'), <ExactTime at={data.collected_since} />)
        : t('아직 한도 관측을 수집하지 않았습니다.')}</small>
    </>}
  </section>;
}
type DetailEntry = { readonly row: UsageRow; readonly name: string };
export function UsageDetailTable({ data, providers }: { readonly data: UsageAnalysisData; readonly providers?: readonly UsageProviderInfo[] }) {
  const names = usageTokenNames(), dimensions = usageDimensions();
  const rowKey = (entry: DetailEntry) => `${data.by}:${String(entry.row.key)}`;
  const columns: TableColumn<DetailEntry>[] = [
    { id: data.by, label: dimensions[data.by] || data.by, minWidth: 160, width: 160, rowHeader: true, kind: 'title',
      sortValue: entry => entry.name, render: entry => <ReadExpandButton label={entry.name} placeKey={`detail-name:${rowKey(entry)}`} /> },
    ...usageTokenKeys.map((key): TableColumn<DetailEntry> => ({ id: key, label: names[key], minWidth: 64, width: 64, kind: 'number',
      sortValue: entry => usageMeasureValue(entry.row.tokens[key], entry.row.coverage.total) === '—' ? '' : entry.row.tokens[key].recorded,
      render: entry => <UsageRead placeKey={`detail:${rowKey(entry)}:${key}`} value={usageMeasureValue(entry.row.tokens[key], entry.row.coverage.total)} text={usageMeasureText(entry.row.tokens[key], entry.row.coverage.total)} /> })),
    ...(['hit', 'reuse'] as const).map((key): TableColumn<DetailEntry> => ({ id: key, label: key === 'hit' ? t('캐시 히트') : t('평균 재사용'),
      minWidth: 64, width: 64, kind: 'number', sortValue: entry => usageRateData(entry.row, key).value ?? '',
      render: entry => <UsageRateRead placeKey={`detail:${rowKey(entry)}:${key}`} aggregate={entry.row} rateKey={key} /> })),
    { id: 'requests', label: t('기록 요청/시도'), minWidth: 64, width: 64, kind: 'number',
      sortValue: entry => entry.row.coverage.total, render: entry => usageNumber(entry.row.coverage.total) },
  ];
  const items = (data.rows ?? []).map(row => {
    const name = usageChoice(data, data.by, row.key, providers);
    return { id: JSON.stringify([data.by, row.key]), textValue: name, value: { row, name } };
  });
  return <section className="usage-detail"><h3>{t('상세 사용량')}</h3>
    <DataTable label={t('상세 사용량')} widthKey="usage-analysis" memory="page" room={data.by}
      saved={columns.slice(1).map(column => column.id)} columns={columns} items={items} />
  </section>;
}
