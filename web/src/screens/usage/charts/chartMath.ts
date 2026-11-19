import { t } from '../../../app/language';
import { usageChoice, usageMeasureValue, usageNumber, usagePercent, usageRateData } from './format';
import type {
  UsageAnalysisData, UsageChartSelection, UsageProviderInfo, UsageRateMetric,
  UsageRelation, UsageRelationInterval, UsageResolvedSelection,
} from './types';

export const usageChartKey = (value: UsageChartSelection | readonly (string | number)[]): string => JSON.stringify(value);
export const usageChartY = (value: number, max: number): number => 164 - 136 * value / (max || 1);

export function usageTimeAxis(from: string, to: string) {
  const start = Date.parse(from), span = Date.parse(to) - start;
  return (at: string) => 40 + (Number.isFinite(span) && span !== 0 ? 576 * (Date.parse(at) - start) / span : 0);
}

export function usageRelationTitle(data: UsageAnalysisData, relation: UsageRelation): string {
  const accounts = [...new Set([
    ...(data.quotas ?? []).map(q => q.provider),
    ...(data.relations ?? []).map(r => r.account_key),
  ])];
  return t('계정 {0} · {1}', accounts.indexOf(relation.account_key) + 1, relation.label);
}

export function buildTokenChart(data: UsageAnalysisData) {
  const series = data.series ?? [], x = usageTimeAxis(data.from, data.to), fromMs = Date.parse(data.from);
  const max = series.reduce((n, point) => Math.max(n, point.tokens.input.recorded, point.tokens.output.recorded), 1);
  const items = series.map(point => {
    const pos = x(Date.parse(point.at) < fromMs ? data.from : point.at);
    const input = point.tokens.input, output = point.tokens.output;
    const known = point.hit_input || 0, cached = point.hit_cached || 0, uncached = known - cached;
    const parts = [
      [-10, uncached, 0, 'usage-uncached'],
      [-10, cached, uncached, 'usage-cached'],
      [-10, Math.max(0, input.recorded - known), known, 'usage-unknown'],
      [2, output.confirmed, 0, 'usage-output'],
      [2, Math.max(0, output.recorded - output.confirmed), output.confirmed, 'usage-unknown'],
    ] as const;
    const rects = parts.filter(([, value]) => value > 0).map(([offset, value, bottom, className]) => ({
      className, x: pos + offset, y: usageChartY(bottom + value, max), width: 8, height: 136 * value / max,
    }));
    return {
      key: { kind: 'tokens', at: point.at } as const,
      pos,
      rects,
      label: `${t('버킷 시작 {0}', point.at)} · ${t('기록 토큰')} ${usageMeasureValue(input, point.coverage.total)} / ${usageMeasureValue(output, point.coverage.total)}`,
    };
  });
  return { max, items };
}

export function buildShareChart(data: UsageAnalysisData, providers?: readonly UsageProviderInfo[]) {
  const rows = data.rows ?? [];
  const values = rows.map(row => row.tokens.input_output?.recorded ?? row.tokens.input.recorded + row.tokens.output.recorded);
  const sum = values.every(value => Number.isFinite(value) && value >= 0) ? values.reduce((n, value) => n + value, 0) : null;
  const items = rows.map((row, index) => {
    const name = usageChoice(data, data.by, row.key, providers), value = values[index];
    const measure = row.tokens.input_output ?? { recorded: value, confirmed: 0, confirmed_n: 0, missing_n: 0, invalid_n: 0 };
    const text = usageMeasureValue(measure, row.coverage.total);
    const rate = sum !== null && sum > 0 && text !== '—' ? value / sum : null;
    return {
      key: { kind: 'share', by: data.by, key: row.key } as const,
      label: `${name} · ${t('기록 토큰')} ${text} / ${usageNumber(sum)} · ${t('비중')} ${usagePercent(rate)}`,
      shortName: name.length > 32 ? `${name.slice(0, 32)}…` : name,
      y: index * 36 + 24,
      barWidth: rate === null ? 0 : rate * 300,
      summaryText: `${text} · ${usagePercent(rate)}`,
    };
  });
  return { sum, height: Math.max(40, rows.length * 36), items };
}

export function buildCacheChart(data: UsageAnalysisData, hiddenRates: readonly UsageRateMetric[] = []) {
  const x = usageTimeAxis(data.from, data.to), fromMs = Date.parse(data.from);
  return (data.series ?? []).flatMap(point => (['hit', 'reuse'] as const).flatMap(metric => {
    const rate = usageRateData(point, metric);
    if (hiddenRates.includes(metric) || rate.value === null) return [];
    return [{
      key: { kind: 'cache', at: point.at, metric } as const,
      metric,
      label: `${point.at} · ${metric === 'hit' ? t('캐시 히트') : t('평균 재사용')} ${rate.summaryPercent} · ${rate.scope}`,
      pos: x(Date.parse(point.at) < fromMs ? data.from : point.at),
      y: usageChartY(rate.value, 1),
    }];
  }));
}

export const usageRelationKey = (
  relation: UsageRelation,
  interval: UsageRelationInterval,
): Extract<UsageChartSelection, { kind: 'relation' }> => ({
  kind: 'relation', account: relation.account_key, label: relation.label, from_seq: interval.from_seq, to_seq: interval.to_seq,
});

export function buildQuotaChart(data: UsageAnalysisData, relation: UsageRelation) {
  const x = usageTimeAxis(data.from, data.to), fromMs = Date.parse(data.from), toMs = Date.parse(data.to);
  const inside = (at: string) => {
    const ms = Date.parse(at);
    return ms >= fromMs && ms < toMs;
  };
  const points = (data.observations ?? []).filter(obs => obs.account_key === relation.account_key)
    .flatMap(obs => (obs.windows ?? []).filter(window => window.label === relation.label)
      .map(window => ({ at: obs.at, seq: obs.seq, used: window.used_percent })));
  const max = points.reduce((n, point) => Number.isFinite(point.used) ? Math.max(n, point.used) : n, 100);
  const title = usageRelationTitle(data, relation);
  const segments = relation.intervals.filter(interval => interval.delta !== null && inside(interval.from) && inside(interval.to))
    .map(interval => {
      const x1 = x(interval.from), y1 = usageChartY(interval.from_used, max);
      const x2 = x(interval.to), y2 = usageChartY(interval.to_used, max);
      return {
        id: usageChartKey([relation.account_key, relation.label, interval.from_seq, interval.to_seq]),
        x1, y1, x2, y2,
      };
    });
  const items = points.filter(point => inside(point.at) && Number.isFinite(point.used) && point.used >= 0).map(point => ({
    key: { kind: 'quota', account: relation.account_key, label: relation.label, seq: point.seq } as const,
    label: `${title} · ${point.at} · ${usageNumber(point.used)}%`,
    cx: x(point.at),
    cy: usageChartY(point.used, max),
  }));
  return { title, max, segments, items };
}

export function buildRelationChart(data: UsageAnalysisData, relation: UsageRelation) {
  const valid = relation.intervals.filter(interval =>
    interval.delta !== null && Number.isFinite(interval.delta) && (interval.reason === '' || interval.reason === 'zero_tokens'));
  const maxX = valid.reduce((n, interval) => Math.max(n, interval.tokens.input_output.confirmed), 1);
  const maxY = valid.reduce((n, interval) => Math.max(n, interval.delta ?? 0), 1);
  const title = usageRelationTitle(data, relation);
  const summary = t(
    '구간 {0}/{1} · 합계 {2}%p / {3} 토큰 · 비율 {4}',
    relation.interval_n, relation.interval_m,
    usageNumber(relation.delta_sum), usageNumber(relation.tokens_sum), usageNumber(relation.ratio),
  );
  const items = valid.map(interval => ({
    key: usageRelationKey(relation, interval),
    label: `${title} · ${interval.from} – ${interval.to} · ${usageNumber(interval.tokens.input_output.confirmed)} · ${usageNumber(interval.delta)}%p`,
    cx: 40 + 576 * interval.tokens.input_output.confirmed / maxX,
    cy: usageChartY(interval.delta ?? 0, maxY),
  }));
  return { title, summary, maxX, maxY, items, excluded: relation.intervals.filter(interval => !valid.includes(interval)) };
}

function resolveQuotaSelection(
  data: UsageAnalysisData,
  key: Extract<UsageChartSelection, { kind: 'quota' | 'relation' }>,
): UsageResolvedSelection | null {
  if (!data.home_available) return null;
  const relation = data.relations?.find(item => item.account_key === key.account && item.label === key.label);
  if (!relation) return null;
  const title = usageRelationTitle(data, relation), modelScope = relation.model_scope || t('전체');
  if (key.kind === 'quota') {
    const observation = data.observations?.find(obs => obs.account_key === key.account && obs.seq === key.seq);
    const window = observation?.windows?.find(item => item.label === key.label);
    return observation && window ? { kind: 'quota', key, relation, title, modelScope, observation, window } : null;
  }
  const interval = relation.intervals.find(item => item.from_seq === key.from_seq && item.to_seq === key.to_seq);
  return interval ? { kind: 'relation', key, relation, title, modelScope, interval } : null;
}

export function resolveChartSelection(
  data: UsageAnalysisData,
  selected?: UsageChartSelection | null,
  providers?: readonly UsageProviderInfo[],
): UsageResolvedSelection | null {
  if (!selected) return null;
  if (selected.kind === 'tokens' || selected.kind === 'cache') {
    if (!data.available || !data.total) return null;
    const point = data.series?.find(item => item.at === selected.at);
    return point ? { kind: 'series', key: selected, point } : null;
  }
  if (selected.kind === 'share') {
    if (!data.available || !data.total || selected.by !== data.by) return null;
    const row = data.rows?.find(item => item.key === selected.key);
    return row ? { kind: 'share', key: selected, row, name: usageChoice(data, data.by, row.key, providers) } : null;
  }
  return resolveQuotaSelection(data, selected);
}
