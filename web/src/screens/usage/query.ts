import type { UsageAnalysisData, UsageChartSelection } from './charts';
import { resolveChartSelection } from './charts/chartMath';

export function dateKey(at: number, zone: string): string {
  const parts = new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(at);
  return ['year', 'month', 'day'].map(key => parts.find(part => part.type === key)!.value).join('-');
}
export function calendarDay(date: string, zone: string): number {
  const guess = Date.parse(date + 'T00:00:00Z');
  let low = guess - 36 * 3600000, high = guess + 36 * 3600000;
  while (high - low > 1) {
    const mid = Math.floor((low + high) / 2);
    if (dateKey(mid, zone) < date) low = mid; else high = mid;
  }
  return high;
}
export function presetRange(name: string, zone: string, now = Date.now()): [string, string] {
  const date = new Date(dateKey(now, zone) + 'T00:00:00Z');
  if (name === 'week') date.setUTCDate(date.getUTCDate() - 6);
  if (name === 'month') date.setUTCDate(1);
  return [new Date(calendarDay(date.toISOString().slice(0, 10), zone)).toISOString(), new Date(now).toISOString()];
}
export function initialQuery(query: URLSearchParams): URLSearchParams {
  const q = new URLSearchParams(query);
  if (!q.has('zone')) q.set('zone', Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
  if (!q.has('from') && !q.has('to')) {
    try { const [from, to] = presetRange('week', q.get('zone')!); q.set('from', from); q.set('to', to); q.set('period', 'week'); } catch { /* Server reports invalid URL zones. */ }
  }
  for (const [key, value] of [['project', 'all'], ['bucket', 'day'], ['by', 'provider']]) if (!q.has(key)) q.set(key, value);
  return q;
}
export function apiQuery(query: URLSearchParams): string {
  const q = new URLSearchParams(query);
  for (const key of ['pick', 'hide', 'period', 'period_before']) q.delete(key);
  q.set('mode', 'analysis'); q.sort(); return q.toString();
}
export function setValues(query: URLSearchParams, key: string, values: readonly string[]) {
  const q = new URLSearchParams(query); q.delete(key);
  for (const value of values) q.append(key, value);
  if (key === 'project' && !values.length) q.set(key, 'all');
  return q;
}
export function validRange(from: string, to: string, zone: string): boolean {
  try { new Intl.DateTimeFormat('en', { timeZone: zone }); } catch { return false; }
  return Number.isFinite(Date.parse(from)) && Number.isFinite(Date.parse(to)) && Date.parse(from) < Date.parse(to);
}
export function periodQuery(query: URLSearchParams, from: string, to: string) {
  if (!validRange(from, to, query.get('zone')!)) return null;
  const q = new URLSearchParams(query);
  q.set('period_before', JSON.stringify([q.get('from'), q.get('to'), q.get('period') || 'custom']));
  q.set('period', 'custom'); q.set('from', from); q.set('to', to); q.delete('pick'); return q;
}
export function bucketEnd(at: string, zone: string, bucket: string): number {
  const start = Date.parse(at);
  if (bucket === 'hour') {
    const fmt = new Intl.DateTimeFormat('en-US', { timeZone: zone, year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', timeZoneName: 'longOffset' });
    const id = fmt.format(start);
    let low = start, high = start + 3600000;
    while (high - low > 1) { const mid = Math.floor((low + high) / 2); if (fmt.format(mid) === id) low = mid; else high = mid; }
    return high;
  }
  const date = new Date(dateKey(start, zone) + 'T00:00:00Z'); date.setUTCDate(date.getUTCDate() + (bucket === 'week' ? 7 : 1));
  return calendarDay(date.toISOString().slice(0, 10), zone);
}
export function readSelection(raw: string | null): UsageChartSelection | null {
  try {
    const value: unknown = JSON.parse(raw || 'null');
    if (!value || typeof value !== 'object' || !('kind' in value)) return null;
    // Resolution against the current response is the authority for selection availability.
    return value as UsageChartSelection;
  } catch { return null; }
}
export function narrowQuery(q: URLSearchParams, data: UsageAnalysisData, selected: UsageChartSelection | null) {
  const resolved = resolveChartSelection(data, selected);
  if (resolved?.kind === 'share') return setValues(q, resolved.key.by, [resolved.key.key === null ? 'null' : resolved.key.key]);
  if (resolved?.kind !== 'series') return null;
  try {
    const from = Math.max(Date.parse(resolved.key.at), Date.parse(q.get('from')!));
    const to = Math.min(bucketEnd(resolved.key.at, q.get('zone')!, q.get('bucket')!), Date.parse(q.get('to')!));
    return periodQuery(q, new Date(from).toISOString(), new Date(to).toISOString());
  } catch { return null; }
}
export function restorePeriod(query: URLSearchParams): URLSearchParams | null {
  try {
    const value: unknown = JSON.parse(query.get('period_before') || 'null');
    if (!Array.isArray(value) || value.length !== 3 || !value.every(v => typeof v === 'string')) return null;
    const [from, to, period] = value as string[];
    if (!validRange(from, to, query.get('zone')!)) return null;
    const q = new URLSearchParams(query); q.set('from', from); q.set('to', to); q.set('period', period); q.delete('period_before'); return q;
  } catch { return null; }
}
