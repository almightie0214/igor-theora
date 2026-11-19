import { expect, it } from 'vitest';
import { apiQuery, bucketEnd, calendarDay, initialQuery, narrowQuery, periodQuery, presetRange, readSelection, restorePeriod, setValues, validRange } from './query';
import { fixture } from './charts/testData';

it('builds default analysis queries without losing repeated filters or ordinary all values', () => {
  const q = initialQuery(new URLSearchParams('provider=codex&provider=claude&model=all'));
  expect(q.get('project')).toBe('all'); expect(q.get('bucket')).toBe('day'); expect(q.get('by')).toBe('provider');
  expect(Date.parse(q.get('to')!)).toBeGreaterThan(Date.parse(q.get('from')!));
  q.set('pick', '{}'); q.append('hide', 'hit'); q.set('period_before', '[]');
  const api = new URLSearchParams(apiQuery(q));
  expect(api.get('mode')).toBe('analysis'); expect(api.getAll('provider')).toEqual(['codex', 'claude']); expect(api.get('model')).toBe('all');
  for (const key of ['pick', 'hide', 'period', 'period_before']) expect(api.has(key)).toBe(false);
  expect(setValues(q, 'model', []).has('model')).toBe(false); expect(setValues(q, 'project', []).get('project')).toBe('all');
});
it.each([
  ['America/New_York', '2026-03-08T17:00:00Z', '2026-03-08T05:00:00.000Z'],
  ['America/Sao_Paulo', '2018-11-04T17:00:00Z', '2018-11-04T03:00:00.000Z'],
  ['UTC', '2026-01-01T17:00:00Z', '2026-01-01T00:00:00.000Z'],
])('uses real calendar days for %s presets', (zone, now, start) => {
  expect(presetRange('today', zone, Date.parse(now))).toEqual([start, new Date(now).toISOString()]);
  expect(Number.isFinite(calendarDay(start.slice(0, 10), zone))).toBe(true);
  const month = presetRange('month', zone, Date.parse(now));
  expect(new Intl.DateTimeFormat('en', { timeZone: zone, day: 'numeric' }).format(new Date(month[0]))).toBe('1');
});
it.each([
  ['Australia/Lord_Howe', '2026-10-03T15:30:00Z', 'hour', '2026-10-03T16:00:00.000Z'],
  ['America/New_York', '2026-11-01T05:00:00Z', 'hour', '2026-11-01T06:00:00.000Z'],
  ['America/New_York', '2026-03-08T05:00:00Z', 'day', '2026-03-09T04:00:00.000Z'],
  ['America/New_York', '2026-03-08T05:00:00Z', 'week', '2026-03-15T04:00:00.000Z'],
])('ends %s %s %s at the next real bucket boundary', (zone, at, bucket, end) => {
  expect(new Date(bucketEnd(at, zone, bucket)).toISOString()).toBe(end);
});
it('narrows only resolved shares or buckets, clips the period, and validates reversible URL periods', () => {
  const data = fixture(), q = new URLSearchParams({ from: data.from, to: data.to, zone: 'UTC', bucket: 'day', period: 'week', provider: 'codex' });
  expect(narrowQuery(q, data, { kind: 'share', by: 'model', key: null })?.get('model')).toBe('null');
  expect(narrowQuery(q, data, { kind: 'share', by: 'provider', key: null })).toBeNull();
  const narrow = narrowQuery(q, data, { kind: 'cache', at: data.series![0].at, metric: 'hit' })!;
  expect(narrow.get('to')).toBe(new Date(data.to).toISOString()); expect(narrow.get('provider')).toBe('codex');
  expect(restorePeriod(narrow)?.get('from')).toBe(data.from);
  for (const raw of ['bad', '{}', '[1,2,3]', '["bad","bad","today"]']) expect(restorePeriod(new URLSearchParams({ period_before: raw, zone: 'UTC' }))).toBeNull();
  expect(readSelection('bad')).toBeNull(); expect(periodQuery(q, 'bad', 'bad')).toBeNull();
  expect(validRange(data.from, data.to, 'bad/zone')).toBe(false); expect(validRange(data.to, data.from, 'UTC')).toBe(false);
});
