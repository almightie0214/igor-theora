import { t } from '../../../app/language';
import { stageName, statusName } from '../../../shell/names';
import type { UsageAggregate, UsageAnalysisData, UsageMeasure, UsageProviderInfo, UsageRateMetric, UsageTokenKey } from './types';

export const usageTokenKeys: readonly UsageTokenKey[] = ['input', 'uncached', 'cached', 'output', 'write', 'write_5m', 'write_1h'];

export function usageTokenNames(): Record<UsageTokenKey, string> {
  return {
    input: t('전체 입력'), uncached: t('비캐시 입력'), cached: t('캐시 읽기'), output: t('출력'),
    write: t('캐시 쓰기'), write_5m: t('쓰기 5분'), write_1h: t('쓰기 1시간'),
  };
}

export function usageDimensions(): Record<string, string> {
  return {
    project: t('프로젝트'), provider: t('프로바이더'), account: t('계정'), model: t('모델'), stage: t('역할'),
    goal: 'Goal', task: 'Task', attempt: t('시도'), round: t('회차'), effort: t('추론 강도'), tier: t('서비스 티어'),
    request_kind: t('요청 종류'), status: t('상태'),
  };
}

export const usageNumber = (value: unknown): string => typeof value === 'number' && Number.isFinite(value)
  ? value.toLocaleString(undefined, { maximumFractionDigits: 20 }) : '—';

export const usagePercent = (value: unknown): string => typeof value === 'number' && Number.isFinite(value)
  ? `${(value * 100).toFixed(1)}%` : '—';

export function usageChoice(
  data: UsageAnalysisData,
  key: string,
  value: string | null,
  providers?: readonly UsageProviderInfo[],
): string {
  if (value === null) return t('미기록');
  const name = data.names?.get(JSON.stringify([key, value]));
  if (name) return name;
  const kinds: Record<string, string> = { response: t('본 응답'), refresh: t('캐시 갱신'), tried: t('전환 전 시도') };
  const resolve: Record<string, () => string> = {
    project: () => data.sources?.find(source => source.id === value)?.name || value,
    provider: () => providers?.find(provider => provider.id === value)?.name || value,
    stage: () => stageName(value),
    status: () => value === 'incomplete' ? t('미완료') : statusName(value),
    request_kind: () => Object.hasOwn(kinds, value) ? kinds[value] : value,
  };
  return Object.hasOwn(resolve, key) ? resolve[key]() : value;
}

// A recorded zero without field evidence across all requests is not an observed zero.
export function usageMeasureValue(measure: UsageMeasure | undefined, total: number): string {
  if (!measure || !Number.isFinite(total) || total <= 0) return '—';
  return measure.recorded === 0 && measure.confirmed_n !== total ? '—' : usageNumber(measure.recorded);
}

export function usageMeasureText(measure: UsageMeasure | undefined, total: number): string {
  const confirmed = measure && measure.confirmed_n > 0 ? usageNumber(measure.confirmed) : '—';
  return `${t('기록값 {0} · 확인값 {1}', usageNumber(measure?.recorded), confirmed)} · ${t(
    '확인 {0}/{1} · 미제공 {2} · 자료 이상 {3}',
    measure?.confirmed_n ?? 0, total, measure?.missing_n ?? 0, measure?.invalid_n ?? 0,
  )}`;
}

export function usageReasons(reasons: Readonly<Record<string, number>> | undefined, key: UsageRateMetric): string {
  const names: Record<string, string> = {
    missing: t('미제공'), invalid: t('자료 이상'),
    zero: key === 'hit' ? t('입력 분모 없음') : t('직전 입력 분모 없음'), request_kind: t('본 응답 외 요청'),
  };
  return Object.entries(reasons ?? {}).filter(([reason, count]) => Boolean(reason) && count > 0)
    .map(([reason, count]) => `${Object.hasOwn(names, reason) ? names[reason] : reason} ${usageNumber(count)}`).join(' · ');
}

export function usageRateData(aggregate: UsageAggregate, key: UsageRateMetric) {
  const coverage = aggregate.coverage;
  const n = key === 'hit' ? coverage.hit_n : coverage.reuse_n;
  const m = key === 'hit' ? coverage.hit_m : coverage.reuse_m;
  const raw = aggregate[key];
  const value = n > 0 && typeof raw === 'number' && Number.isFinite(raw) ? raw : null;
  const scope = t('계산 가능 {0}/{1}', n, m);
  const basis = key === 'hit'
    ? t('히트 분자 {0} / 입력 분모 {1}', usageNumber(aggregate.hit_cached), usageNumber(aggregate.hit_input))
    : t('요청별 재사용률의 동일 비중 평균');
  const sum = key === 'reuse' ? t('재사용 비율 합 {0} / 계산 가능 {1}', usageNumber(aggregate.reuse_sum), n) : '';
  const reasons = usageReasons(key === 'hit' ? coverage.hit_reasons : coverage.reuse_reasons, key);
  return { value, scope, summaryPercent: usagePercent(value), detail: [scope, basis, sum, reasons].filter(Boolean).join(' · ') };
}

export function usageIntervalReason(reason: string): string {
  const names: Record<string, string> = {
    unobserved: t('관측 없음'), start_unknown: t('주기 시작 미확인'),
    reset_unknown: t('리셋 미확인'), reset_expired: t('리셋 지남'), reset_boundary: t('리셋 경계'),
    observation_error: t('관측 오류'), disappeared: t('창 소멸'), same_at: t('동일 시각'), decrease: t('사용률 하락'),
    partial_period: t('부분 기간'), invalid_percent: t('사용률 자료 이상'), partial_sources: t('출처 일부 누락'),
    token_scope_unknown: t('토큰 범위 미확인'), tokens_unconfirmed: t('토큰 미확인'), zero_tokens: t('선택 토큰 없음'),
  };
  return Object.hasOwn(names, reason) ? names[reason] : reason;
}
