import { afterEach, beforeEach } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../../app/language';
import type { UsageAggregate, UsageAnalysisData, UsageMeasure, UsageRelationInterval } from './types';

const savedLanguage = { langCode, languages, t };

beforeEach(() => applyLanguage({
  langCode: 'ko',
  languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (match, n: string) =>
    args[Number(n)] === undefined ? match : String(args[Number(n)])),
}));

afterEach(() => applyLanguage(savedLanguage));

export const at = (hour: number) => `2026-01-01T${String(hour).padStart(2, '0')}:00:00Z`;

export const measure = (
  recorded: number,
  confirmed = recorded,
  confirmed_n = 4,
  missing_n = 0,
  invalid_n = 0,
): UsageMeasure => ({ recorded, confirmed, confirmed_n, missing_n, invalid_n });

export const aggregate = {
  tokens: {
    input: measure(1100, 1000), cached: measure(800), uncached: measure(300, 200), output: measure(90),
    input_output: measure(1190, 1090), write: measure(5), write_5m: measure(0, 0, 0, 4), write_1h: measure(0),
  },
  hit: 0.8,
  reuse: 0.3,
  hit_input: 1000,
  hit_cached: 800,
  reuse_sum: 0.6,
  coverage: {
    total: 4, hit_n: 3, hit_m: 4, reuse_n: 2, reuse_m: 4,
    hit_reasons: { '': 3, missing: 1 }, reuse_reasons: { '': 2, request_kind: 1, unknown: 1 },
  },
} satisfies UsageAggregate;

export const account = 'account<&>';
export const label = ' 1주 · model<&> ';
export const reset = '2026-01-08T00:00:00Z';

export const excludedReasons = [
  'reset_unknown', 'reset_boundary', 'observation_error', 'disappeared', 'same_at', 'decrease',
  'partial_period', 'invalid_percent', 'partial_sources', 'token_scope_unknown', 'tokens_unconfirmed',
] as const;

export function interval(seq: number, reason = '', delta: number | null = 2): UsageRelationInterval {
  return {
    from: reason === 'partial_period' ? '2025-12-31T23:00:00Z' : at(seq),
    to: at(seq + 1),
    from_seq: seq,
    to_seq: seq + 1,
    from_used: 10,
    to_used: 12,
    from_reset: reset,
    to_reset: reset,
    seconds: 3600,
    delta,
    reason,
    ratio: delta === null ? null : delta / 1090,
    tokens: reason === 'zero_tokens' ? { ...aggregate.tokens, input_output: measure(0) } : aggregate.tokens,
    coverage: aggregate.coverage,
  };
}

export function fixture(): UsageAnalysisData {
  const relation = {
    account_key: account,
    label,
    model_scope: 'model<&>',
    cycle: { start: null, end: reset, reason: 'start_unknown' },
    intervals: [
      interval(1),
      ...excludedReasons.map((reason, i) => interval(i + 2, reason, i < 8 ? null : 2)),
      interval(14, 'zero_tokens', 0),
    ],
    delta_sum: 2,
    tokens_sum: 1090,
    interval_n: 2,
    interval_m: 13,
    ratio: 2 / 1090,
  };
  return {
    available: true,
    home_available: true,
    from: at(0),
    to: at(23),
    zone: 'UTC',
    as_of: at(2),
    by: 'model',
    sources: [{ id: 'a', name: 'First <project>' }],
    total: aggregate,
    rows: [{ ...aggregate, key: 'model<&>' }, { ...aggregate, key: null }],
    series: [{ ...aggregate, at: at(1) }, { ...aggregate, at: at(4), hit: 0, reuse: 0, hit_cached: 0, reuse_sum: 0 }],
    observations: [
      ...Array.from({ length: 16 }, (_, i) => ({
        account_key: account,
        at: at(i + 1),
        seq: i + 1,
        kind: 'merge',
        windows: [
          { label, used_percent: i === 0 ? 10 : 12, resets_at: reset },
          { label: '5h', used_percent: i + 1, resets_at: reset },
        ],
      })),
      { account_key: 'second', at: at(1), seq: 100, kind: 'merge', windows: [{ label, used_percent: 45, resets_at: reset }] },
    ],
    relations: [
      relation,
      { ...relation, label: '5h', intervals: [], interval_n: 0, interval_m: 0, delta_sum: 0, tokens_sum: 0, ratio: null },
      { ...relation, account_key: 'second', intervals: [interval(1)], delta_sum: 9, ratio: 9 / 1090 },
    ],
  };
}
