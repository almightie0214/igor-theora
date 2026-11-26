import { expect, it } from 'vitest';
import {
  buildCacheChart, buildQuotaChart, buildRelationChart, buildShareChart, buildTokenChart,
  resolveChartSelection, usageChartKey, usageChartY, usageRelationKey, usageTimeAxis,
} from './chartMath';
import {
  usageChoice, usageDimensions, usageIntervalReason, usageMeasureText, usageMeasureValue,
  usageNumber, usagePercent, usageRateData, usageReasons, usageTokenKeys, usageTokenNames,
} from './format';
import { dateAt, keyCredits, quotaCredits, quotaName, quotaTone, quotaWindowLabel, quotaWindowView, relativeTime, stamp } from './time';
import { account, aggregate, at, excludedReasons, fixture, interval, label, measure, reset } from './testData';

it.each([
  [1400, '1,400'], [0, '0'], [0.001834862385321101, '0.001834862385321101'],
  [null, '—'], [undefined, '—'], [NaN, '—'], [Infinity, '—'], [-Infinity, '—'], ['10', '—'],
])('formats numbers %s', (input, expected) => {
  expect(usageNumber(input)).toBe(expected);
});

it.each([
  [0.425, '42.5%'], [850 / 1100, '77.3%'], [0, '0.0%'], [1, '100.0%'],
  [null, '—'], [undefined, '—'], [NaN, '—'], [Infinity, '—'],
])('formats percentages %s', (input, expected) => {
  expect(usagePercent(input)).toBe(expected);
});

it.each([
  [measure(0, 0, 4), 4, '0', '기록값 0 · 확인값 0 · 확인 4/4 · 미제공 0 · 자료 이상 0'],
  [measure(0, 0, 0, 4, 0), 4, '—', '기록값 0 · 확인값 — · 확인 0/4 · 미제공 4 · 자료 이상 0'],
  [measure(0, 0, 0, 0, 4), 4, '—', '기록값 0 · 확인값 — · 확인 0/4 · 미제공 0 · 자료 이상 4'],
  [measure(0, 0, 0, 0, 0), 4, '—', '기록값 0 · 확인값 — · 확인 0/4 · 미제공 0 · 자료 이상 0'],
  [measure(0, 0, 1, 1, 0), 2, '—', '기록값 0 · 확인값 0 · 확인 1/2 · 미제공 1 · 자료 이상 0'],
  [measure(1400, 1100, 2, 1, 3), 6, '1,400', '기록값 1,400 · 확인값 1,100 · 확인 2/6 · 미제공 1 · 자료 이상 3'],
  [undefined, 4, '—', '기록값 — · 확인값 — · 확인 0/4 · 미제공 0 · 자료 이상 0'],
  [measure(10), 0, '—', '기록값 10 · 확인값 10 · 확인 4/0 · 미제공 0 · 자료 이상 0'],
] as const)('distinguishes confirmed zero from missing, invalid, unknown and partial zero %#', (input, total, short, detail) => {
  expect(usageMeasureValue(input, total)).toBe(short);
  expect(usageMeasureText(input, total)).toBe(detail);
});

it('preserves distinct hit and reuse denominators and zero reasons', () => {
  expect(usageTokenKeys).toEqual(['input', 'uncached', 'cached', 'output', 'write', 'write_5m', 'write_1h']);
  expect(usageTokenNames().write_5m).toBe('쓰기 5분');
  expect(usageDimensions().request_kind).toBe('요청 종류');
  expect(usageRateData(aggregate, 'hit')).toEqual({
    value: 0.8, summaryPercent: '80.0%', scope: '계산 가능 3/4',
    detail: '계산 가능 3/4 · 히트 분자 800 / 입력 분모 1,000 · 미제공 1',
  });
  expect(usageRateData(aggregate, 'reuse')).toEqual({
    value: 0.3, summaryPercent: '30.0%', scope: '계산 가능 2/4',
    detail: '계산 가능 2/4 · 요청별 재사용률의 동일 비중 평균 · 재사용 비율 합 0.6 / 계산 가능 2 · 본 응답 외 요청 1 · unknown 1',
  });
  expect(usageReasons({ '': 2, zero: 1, missing: 0 }, 'hit')).toBe('입력 분모 없음 1');
  expect(usageReasons({ '': 2, zero: 1 }, 'reuse')).toBe('직전 입력 분모 없음 1');
  expect(usageReasons({ toString: 1 }, 'hit')).toBe('toString 1');
  expect(usageRateData({ ...aggregate, hit: 0, coverage: { ...aggregate.coverage, hit_n: 0 } }, 'hit'))
    .toMatchObject({ value: null, summaryPercent: '—', scope: '계산 가능 0/4' });
  expect(usageRateData({ ...aggregate, hit: 0, coverage: { ...aggregate.coverage, hit_n: 2 } }, 'hit'))
    .toMatchObject({ value: 0, summaryPercent: '0.0%', scope: '계산 가능 2/4' });
});

it.each([
  ['account', null, '미기록'], ['account', 'null', 'null'],
  ['project', 'a', 'First <project>'], ['project', 'gone', 'gone'],
  ['provider', 'codex', 'Codex'], ['provider', 'other', 'other'],
  ['stage', 'implement', '구현'], ['stage', 'gate', 'Gate'],
  ['status', 'completed', '완료'], ['status', 'incomplete', '미완료'],
  ['request_kind', 'response', '본 응답'], ['request_kind', 'refresh', '캐시 갱신'],
  ['request_kind', 'tried', '전환 전 시도'], ['request_kind', 'toString', 'toString'],
  ['goal', 'a/g', 'Goal name'], ['task', 'a/g/t', 'Task name'],
  ['toString', 'raw', 'raw'], ['model', '<&>', '<&>'],
] as const)('keeps %s choice %s separate from its display name', (key, value, expected) => {
  const data = { ...fixture(), names: new Map([['["goal","a/g"]', 'Goal name'], ['["task","a/g/t"]', 'Task name']]) };
  expect(usageChoice(data, key, value, [{ id: 'codex', name: 'Codex' }])).toBe(expected);
});

it.each([
  ['', ''], ['unobserved', '관측 없음'], ['start_unknown', '주기 시작 미확인'],
  ['reset_unknown', '리셋 미확인'], ['reset_expired', '리셋 지남'], ['reset_boundary', '리셋 경계'],
  ['observation_error', '관측 오류'], ['disappeared', '창 소멸'], ['same_at', '동일 시각'],
  ['decrease', '사용률 하락'], ['partial_period', '부분 기간'], ['invalid_percent', '사용률 자료 이상'],
  ['partial_sources', '출처 일부 누락'], ['token_scope_unknown', '토큰 범위 미확인'],
  ['tokens_unconfirmed', '토큰 미확인'], ['zero_tokens', '선택 토큰 없음'],
  ['custom', 'custom'], ['toString', 'toString'],
])('translates interval reason %s', (code, expected) => {
  expect(usageIntervalReason(code)).toBe(expected);
});

it.each([
  [at(0), 40], [at(6), 184], [at(12), 328], ['2026-01-02T00:00:00Z', 616],
])('maps time %s on [from, to) axis', (time, expected) => {
  expect(usageTimeAxis(at(0), '2026-01-02T00:00:00Z')(time)).toBe(expected);
});

it.each([
  [0, 100, 164], [50, 100, 96], [100, 100, 28], [60, 120, 96], [120, 120, 28], [0, 0, 164],
])('maps value %s on y-axis max %s', (value, max, expected) => {
  expect(usageChartY(value, max)).toBe(expected);
  expect(usageTimeAxis(at(0), at(0))(at(0))).toBe(40);
});

it('decomposes confirmed hit pair vs unconfirmed recorded stacks without fabricating missing buckets', () => {
  const preStart = {
    ...aggregate, at: '2025-12-31T23:00:00Z', hit_input: 70, hit_cached: 20,
    tokens: { ...aggregate.tokens, input: measure(100, 80, 3, 1), output: measure(50, 40, 3, 1) },
  };
  const confirmedZero = {
    ...aggregate, at: at(12), hit_input: 0, hit_cached: 0,
    tokens: { ...aggregate.tokens, input: measure(0, 0, 4), output: measure(0, 0, 4) },
  };
  const unconfirmedZero = {
    ...aggregate, at: at(18), hit_input: 0, hit_cached: 0,
    tokens: { ...aggregate.tokens, input: measure(0, 0, 0, 4), output: measure(0, 0, 0, 4) },
  };
  const input = { ...fixture(), to: '2026-01-02T00:00:00Z', series: [preStart, confirmedZero, unconfirmedZero] };
  const before = JSON.stringify(input);
  const chart = buildTokenChart(input);
  expect(JSON.stringify(input)).toBe(before);
  expect(chart.max).toBe(100);
  expect(chart.items.map(item => [item.key, item.pos])).toEqual([
    [{ kind: 'tokens', at: '2025-12-31T23:00:00Z' }, 40],
    [{ kind: 'tokens', at: at(12) }, 328],
    [{ kind: 'tokens', at: at(18) }, 472],
  ]);
  // 100 recorded input = 50 uncached + 20 cached + 30 unconfirmed, not the 80 confirmed input field.
  expect(chart.items[0].rects.map(rect => [rect.x, rect.y, rect.height])).toEqual([
    [30, 96, 68], [30, 68.8, 27.2], [30, 28, 40.8], [42, 109.6, 54.4], [42, 96, 13.6],
  ]);
  expect(chart.items[1].rects).toEqual([]);
  expect(chart.items[1].label).toBe(`버킷 시작 ${at(12)} · 기록 토큰 0 / 0`);
  expect(chart.items[2].rects).toEqual([]);
  expect(chart.items[2].label).toBe(`버킷 시작 ${at(18)} · 기록 토큰 — / —`);
  expect(buildTokenChart({ ...fixture(), series: [] })).toEqual({ max: 1, items: [] });
});

it.each([
  [[measure(300), measure(100)], 400, [[225, '300 · 75.0%'], [75, '100 · 25.0%']]],
  [[measure(400), measure(0, 0, 4), measure(0, 0, 0, 4)], 400, [[300, '400 · 100.0%'], [0, '0 · 0.0%'], [0, '— · —']]],
  [[measure(0, 0, 4), measure(0, 0, 0, 4)], 0, [[0, '0 · —'], [0, '— · —']]],
] as const)('computes whole-group share denominator and zero certainty %#', (measures, expectedSum, expected) => {
  const keys: readonly (string | null)[] = ['a', null, 'null'];
  const rows = measures.map((input_output, i) => ({
    ...aggregate, key: keys[i], tokens: { ...aggregate.tokens, input_output },
  }));
  const chart = buildShareChart({ ...fixture(), by: 'account', rows });
  expect(chart.sum).toBe(expectedSum);
  expect(chart.items.map(item => [item.barWidth, item.summaryText])).toEqual(expected);
  expect(chart.items.map(item => item.key)).toEqual(measures.map((_, i) => ({ kind: 'share', by: 'account', key: keys[i] })));
});

it('keeps raw share keys separate from truncated labels and sums fallback input+output', () => {
  const longName = 'Project-1234567890-1234567890-12345';
  const data = {
    ...fixture(), by: 'project', sources: [{ id: 'p1', name: longName }],
    rows: [
      { ...aggregate, key: 'p1', tokens: { ...aggregate.tokens, input_output: undefined, input: measure(150), output: measure(50) } },
      { ...aggregate, key: null, tokens: { ...aggregate.tokens, input_output: undefined, input: measure(200), output: measure(0) } },
    ],
  };
  const chart = buildShareChart(data);
  expect(chart.sum).toBe(400);
  expect(chart.items[0]).toMatchObject({
    key: { kind: 'share', by: 'project', key: 'p1' },
    shortName: `${longName.slice(0, 32)}…`, barWidth: 150, summaryText: '200 · 50.0%',
  });
  expect(chart.items[0].label).toContain(longName);
  expect(chart.items[1]).toMatchObject({
    key: { kind: 'share', by: 'project', key: null }, shortName: '미기록', barWidth: 150, summaryText: '200 · 50.0%',
  });
  expect(buildShareChart({ ...fixture(), rows: [] }).items).toEqual([]);
});

it.each(['missing', 'unknown', 'invalid', 'zero', 'request_kind'])('maps cache rates without treating unavailable %s as zero', reason => {
  const preStart = { ...aggregate, at: '2025-12-31T23:00:00Z', hit: 0.5, reuse: 0.25 };
  const zeroAndUnavailable = {
    ...aggregate, at: at(18), hit: 0, reuse: 0,
    coverage: { ...aggregate.coverage, hit_n: 1, hit_m: 4, reuse_n: 0, reuse_m: 4, reuse_reasons: { [reason]: 4 } },
  };
  const bothUnavailable = {
    ...aggregate, at: at(12), hit: 0, reuse: null,
    coverage: { ...aggregate.coverage, hit_n: 0, reuse_n: 0, hit_reasons: { [reason]: 4 }, reuse_reasons: { [reason]: 4 } },
  };
  const data = { ...fixture(), to: '2026-01-02T00:00:00Z', series: [preStart, bothUnavailable, zeroAndUnavailable] };
  expect(buildCacheChart(data).map(item => [item.key, item.pos, item.y, item.label])).toEqual([
    [{ kind: 'cache', at: '2025-12-31T23:00:00Z', metric: 'hit' }, 40, 96, '2025-12-31T23:00:00Z · 캐시 히트 50.0% · 계산 가능 3/4'],
    [{ kind: 'cache', at: '2025-12-31T23:00:00Z', metric: 'reuse' }, 40, 130, '2025-12-31T23:00:00Z · 평균 재사용 25.0% · 계산 가능 2/4'],
    [{ kind: 'cache', at: at(18), metric: 'hit' }, 472, 164, `${at(18)} · 캐시 히트 0.0% · 계산 가능 1/4`],
  ]);
  expect(buildCacheChart(data, ['hit']).map(item => item.metric)).toEqual(['reuse']);
  expect(buildCacheChart(data, ['hit', 'reuse'])).toEqual([]);
});

it('separates account/window quota pairs from token-scope scatter exclusions', () => {
  const data = fixture(), [first, second, third] = data.relations!;
  expect(buildQuotaChart(data, first).segments.map(item => JSON.parse(item.id)))
    .toEqual([1, 10, 11, 12, 14].map(seq => [account, label, seq, seq + 1]));
  const secondWindow = buildQuotaChart(data, second).items;
  expect(secondWindow.map(item => [item.key.account, item.key.label, item.key.seq]))
    .toEqual(Array.from({ length: 16 }, (_, i) => [account, '5h', i + 1]));
  for (const [index, expectedY] of [[0, 162.64], [4, 157.2], [9, 150.4], [15, 142.24]]) {
    expect(secondWindow[index].cy).toBeCloseTo(expectedY, 10);
  }
  expect(buildQuotaChart(data, third).items.map(item => [item.key.account, item.cy])).toEqual([['second', 102.8]]);
  expect(buildQuotaChart(data, third).title).toBe(`계정 2 · ${label}`);
  const relation = buildRelationChart(data, first);
  expect(relation.excluded.map(item => item.reason)).toEqual(excludedReasons);
  expect(relation.summary).toBe('구간 2/13 · 합계 2%p / 1,090 토큰 · 비율 0.001834862385321101');
  expect(buildRelationChart(data, second).summary).toBe('구간 0/0 · 합계 0%p / 0 토큰 · 비율 —');
  expect(buildRelationChart(data, third).summary).toContain('합계 9%p');
  const sample = {
    ...first,
    intervals: [
      { ...interval(1, '', 10), tokens: { ...aggregate.tokens, input_output: measure(1200, 500) } },
      { ...interval(2, 'zero_tokens', 40), tokens: { ...aggregate.tokens, input_output: measure(0, 0) } },
      { ...interval(3, '', 20), tokens: { ...aggregate.tokens, input_output: measure(1000, 1000) } },
      interval(4, 'tokens_unconfirmed', 25), interval(5, 'decrease', null),
    ],
  };
  const scatter = buildRelationChart(data, sample);
  expect([scatter.maxX, scatter.maxY]).toEqual([1000, 40]);
  expect(scatter.items.map(item => [item.key.from_seq, item.cx, item.cy])).toEqual([
    [1, 328, 130], [2, 40, 28], [3, 616, 96],
  ]);
  expect(scatter.excluded.map(item => [usageRelationKey(sample, item).from_seq, item.reason, item.delta]))
    .toEqual([[4, 'tokens_unconfirmed', 25], [5, 'decrease', null]]);
});

it('clips quota points and direct segments to [from, to) without extrapolating or clamping raw percent', () => {
  const data = fixture(), first = data.relations![0];
  const quota = buildQuotaChart({
    ...data, from: at(0), to: at(4),
    observations: [
      { account_key: account, at: '2025-12-31T23:59:59Z', seq: 0, windows: [{ label, used_percent: 5, resets_at: reset }] },
      { account_key: account, at: at(0), seq: 1, windows: [{ label, used_percent: 60, resets_at: reset }] },
      { account_key: account, at: at(2), seq: 2, windows: [{ label, used_percent: 120, resets_at: reset }] },
      { account_key: account, at: at(3), seq: 3, windows: [{ label, used_percent: -1, resets_at: reset }] },
      { account_key: account, at: at(4), seq: 4, windows: [{ label, used_percent: 80, resets_at: reset }] },
    ],
  }, {
    ...first,
    intervals: [
      { ...interval(0), from: '2025-12-31T23:59:59Z', to: at(0) },
      { ...interval(1), from: at(0), to: at(2), from_used: 60, to_used: 120 },
      { ...interval(2), from: at(2), to: at(4), from_used: 120, to_used: 80 },
    ],
  });
  expect(quota.max).toBe(120);
  expect(quota.items.map(item => [item.key, item.cx, item.cy])).toEqual([
    [{ kind: 'quota', account, label, seq: 1 }, 40, 96],
    [{ kind: 'quota', account, label, seq: 2 }, 328, 28],
  ]);
  expect(quota.segments).toEqual([{
    id: usageChartKey([account, label, 1, 2]), x1: 40, y1: 96, x2: 328, y2: 28,
  }]);
});

it('resolves raw keys without retargeting removed, regrouped or unavailable entries', () => {
  const data = fixture();
  const nullShare = { kind: 'share', by: 'model', key: null } as const;
  expect(usageChartKey(nullShare)).toBe('{"kind":"share","by":"model","key":null}');
  expect(resolveChartSelection(data, nullShare)).toMatchObject({ kind: 'share', name: '미기록', row: data.rows![1] });
  expect(resolveChartSelection({ ...data, rows: [{ ...aggregate, key: 'null' }, { ...aggregate, key: '미기록' }] }, nullShare)).toBeNull();
  expect(resolveChartSelection({ ...data, by: 'account' }, nullShare)).toBeNull();
  expect(resolveChartSelection({ ...data, available: false, total: null }, nullShare)).toBeNull();
  expect(resolveChartSelection(data, { kind: 'tokens', at: at(1) }))
    .toMatchObject({ kind: 'series', point: data.series![0] });
  expect(resolveChartSelection(data, { kind: 'cache', at: at(4), metric: 'reuse' }))
    .toMatchObject({ kind: 'series', point: data.series![1] });
  expect(resolveChartSelection(data, { kind: 'tokens', at: at(9) })).toBeNull();
  expect(resolveChartSelection(data)).toBeNull();
  const quotaPick = { kind: 'quota', account, label, seq: 2 } as const;
  expect(resolveChartSelection(data, quotaPick)).toMatchObject({
    kind: 'quota', title: `계정 1 · ${label}`, modelScope: 'model<&>', window: { label, used_percent: 12 },
  });
  expect(resolveChartSelection(data, { ...quotaPick, label: label.trim() })).toBeNull();
  expect(resolveChartSelection(data, { ...quotaPick, account: '계정 1' })).toBeNull();
  expect(resolveChartSelection(data, { ...quotaPick, seq: 99 })).toBeNull();
  expect(resolveChartSelection({ ...data, home_available: false }, quotaPick)).toBeNull();
  expect(resolveChartSelection(data, { kind: 'relation', account, label, from_seq: 8, to_seq: 9 }))
    .toMatchObject({ kind: 'relation', interval: { reason: 'partial_period', delta: null } });
  expect(resolveChartSelection(data, { kind: 'relation', account, label, from_seq: 12, to_seq: 13 }))
    .toMatchObject({ kind: 'relation', interval: { reason: 'tokens_unconfirmed', delta: 2 } });
  expect(resolveChartSelection(data, { kind: 'relation', account, label, from_seq: 12, to_seq: 99 })).toBeNull();
});

it.each([
  [0, '방금'], [1000, '1분 이내 후'], [-10 * 60000, '10분 전'], [15 * 60000, '15분 후'],
  [(3 * 3600 + 16 * 60) * 1000, '3시간 16분 후'], [-2 * 3600000, '2시간 전'],
  [(53 * 3600 + 30 * 60) * 1000, '2일 5시간 후'], [48 * 3600000, '2일 후'],
  [-79 * 3600000, '3일 7시간 전'], [-72 * 3600000, '3일 전'],
])('computes observation-relative time at offset %s', (offsetMs, expected) => {
  const now = Date.parse('2026-10-15T12:00:00Z');
  expect(relativeTime(new Date(now + offsetMs).toISOString(), now)).toBe(expected);
});

it('retains precise observation stamps and rejects absent timestamps', () => {
  for (const invalid of ['0001-01-01T00:00:00Z', 'bad', '', null, undefined]) {
    expect(dateAt(invalid)).toBeNull();
    expect(stamp(invalid)).toBe('—');
    expect(relativeTime(invalid, 100)).toBe('관측 없음');
  }
  expect(stamp('2026-10-15T15:12:00Z')).toBe('2026-10-16 00:12 KST');
  expect(relativeTime(at(1), NaN)).toBe('관측 없음');
});

it.each([
  ['alice@example.com', undefined, 'al***@example.com'], ['ab@example.com', undefined, 'a***@example.com'],
  ['a@example.com', undefined, '***@example.com'], ['😀한글@example.com', undefined, '😀한***@example.com'],
  ['codex-2', 'codex-2', ''], ['팀 별칭', 'codex-2', '팀 별칭'],
])('formats quota display name %s without rewriting its key', (name, key, expected) => {
  expect(quotaName(name, key)).toBe(expected);
});

it.each([
  [0, '0'], ['0', '0'], ['62400.651', '62,400.65'], ['12.345', '12.35'],
  ['$3.1415', '$3.1415'], ['unlimited', 'unlimited'], ['', '—'], ['  ', '—'], [null, '—'],
] as const)('formats quota credits %s', (input, expected) => {
  expect(quotaCredits(input)).toBe(expected);
});

it.each([
  [undefined, 'API 크레딧'], [null, 'API 크레딧'], ['', 'API 크레딧'], ['  ', 'API 크레딧'],
  [0, '잔액 0'], ['0', '잔액 0'], ['$0.00', '잔액 $0.00'], ['$34.14', '잔액 $34.14'], ['12.345', '잔액 12.35'],
] as const)('formats API key credits %s', (input, expected) => {
  expect(keyCredits(input)).toBe(expected);
});

it.each([
  [90, '', 'critical'], [89.5, '', 'critical'], [75, '', 'warning'], [74.6, '', 'warning'],
  [74, '', ''], [20, 'warning', 'warning'], [20, 'normal', ''],
])('computes quota tone for %s with severity %s', (value, severity, expected) => {
  expect(quotaTone(value, severity)).toBe(expected);
});

it('computes quota observation resets and clamped fills without losing raw percent or labels', () => {
  const now = Date.parse('2026-10-15T12:00:00Z');
  const over = { label: '1주 · 모델', used_percent: 123.456789, resets_at: new Date(now + 3600000).toISOString() };
  expect(quotaWindowView(over, now)).toEqual({
    label: '1주 · 모델', fill: 100, roundedPercent: '123%', exactPercent: '123.456789%',
    tone: 'critical', resetPending: false, resetRelative: '1시간 후',
  });
  expect(quotaWindowLabel({ label, label_text: '' })).toBe('');
  expect(quotaWindowLabel({ label: '1주 · model<&>' })).toBe('1주 · model<&>');
  expect(quotaWindowView({ label: '5h', used_percent: -5, resets_at: new Date(now).toISOString() }, now)).toEqual({
    label: '5h', fill: 0, roundedPercent: '-5%', exactPercent: '-5%',
    tone: '', resetPending: true, resetRelative: '갱신 대기',
  });
  expect(quotaWindowView({ label: '5h', used_percent: 0, resets_at: '0001-01-01T00:00:00Z' }, now))
    .toMatchObject({ fill: 0, exactPercent: '0%', resetPending: true, resetRelative: '갱신 대기' });
});
