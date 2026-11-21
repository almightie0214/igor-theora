import { t } from '../../app/language';
import { workRows } from '../chat/workRows';
import { resultTools } from './format';
import type { Event, EventRow, Item, Run, RunView } from './types';

type Model = { event: Event; usage: string };
type Accumulator = { items: Item[]; request?: Event; refresh?: Event; model: string; effort: string; pending?: Model };
function row(event: Event, usage = ''): EventRow {
  return { key: `event:${event.seq}`, event, seq: event.seq, more: Boolean(event.more), usage, usageTitle: event.usage_title ?? '' };
}
function duration(event: Event, request?: Event) {
  const seconds = Math.max(0, Math.round((Date.parse(event.at ?? '') - Date.parse(request?.at ?? '')) / 1000));
  return (event.usage ?? '') + (Number.isFinite(seconds) ? ` · ${t('{0}초', seconds)}` : '');
}
function modelRow(model: Model, label: string, text: string) {
  return row({ ...model.event, label, text, more: true }, model.usage);
}
function flush(acc: Accumulator) {
  if (!acc.pending) return;
  acc.items.push(modelRow(acc.pending, '모델', t('(호출 {0}개)', acc.pending.event.calls ?? 0)));
  acc.pending = undefined;
}
function applyModel(acc: Accumulator, event: Event) {
  if (event.refresh) {
    if (event.kind === 'model_request') acc.refresh = event;
    else {
      acc.items.push(modelRow({ event, usage: duration(event, acc.refresh) }, '캐시 갱신', ''));
      acc.refresh = undefined;
    }
    return;
  }
  if (event.kind === 'model_request') {
    if (event.inputs?.length) acc.items.push(row({ ...event, more: true }));
    acc.request = event; acc.effort = event.effort ?? ''; return;
  }
  flush(acc);
  if (acc.model && acc.model !== event.model) acc.items.push({
    ...row({ ...event, label: '모델 전환', text: `${acc.model} · ${event.model}`, more: false }), key: `switch:${event.seq}`,
  });
  acc.model = event.model ?? '';
  if (event.served?.length) acc.items.push({
    ...row({ ...event, label: '응답 모델', text: `${event.requested_model} · ${event.served.join(', ')}`, more: false }), key: `served:${event.seq}`,
  });
  const pending = { event, usage: duration(event, acc.request) };
  acc.request = undefined;
  if (event.message || event.calls === 0) acc.items.push(modelRow(pending, '모델', event.message || t('(빈 응답)')));
  else acc.pending = pending;
}
function pair(items: readonly Item[], event: Event) {
  const events = items.filter((item): item is EventRow => 'event' in item);
  if (event.call) return events.find(item => item.event.kind === 'tool_call' && item.event.call === event.call && !item.result);
  const last = events.at(-1);
  return last?.event.kind === 'tool_call' && !last.event.call && !last.result ? last : undefined;
}
function applyEvent(acc: Accumulator, event: Event) {
  if (event.kind === 'model_request' || event.kind === 'model_response') { applyModel(acc, event); return; }
  const paired = event.kind === 'tool_result' ? pair(acc.items, event) : undefined;
  if (paired) {
    paired.result = event;
    if (event.tone === 'error' || resultTools.includes(paired.event.label ?? '')) paired.seq = event.seq;
    return;
  }
  const next = row(event);
  if (event.kind === 'tool_call' && acc.pending) {
    next.usage = acc.pending.usage; next.usageTitle = acc.pending.event.usage_title ?? ''; acc.pending = undefined;
  }
  acc.items.push(next);
}
function projectItems(run: Run) {
  const acc: Accumulator = { items: [], model: '', effort: '' };
  for (const item of workRows(run.events)) {
    if (item.kind === 'commentary') acc.items.push({ key: item.key, commentary: item.item.text, truncated: Boolean(item.item.truncated) });
    else applyEvent(acc, item.event as Event);
  }
  if (!run.open) flush(acc);
  return acc;
}
function shareItems(previous: readonly Item[], next: readonly Item[]) {
  const byKey = new Map(previous.map(item => [item.key, item]));
  return next.map(item => {
    const old = byKey.get(item.key);
    return old && JSON.stringify(old) === JSON.stringify(item) ? old : item;
  });
}
function sameList<T>(left: readonly T[], right: readonly T[]) { return left.length === right.length && left.every((item, i) => item === right[i]); }
function sameRun(old: RunView, candidate: RunView) {
  return old.header === candidate.header && old.model === candidate.model && old.effort === candidate.effort &&
    old.open === candidate.open && old.items === candidate.items && old.gates === candidate.gates;
}
/** Presentation identities remain stable across gap refills and SSE appends. React
 * only paints changed rows; model and call/result pairing never crosses a run. */
export class LogProjection {
  private sources = new WeakMap<Run, RunView>();
  private previous = new Map<number, RunView>();
  private last: readonly RunView[] = [];
  project(runs: readonly Run[]) {
    const next = runs.map(run => this.projectRun(run));
    if (!sameList(next, this.last)) this.last = next;
    return this.last;
  }
  private projectRun(run: Run): RunView {
    const cached = this.sources.get(run);
    if (cached) return cached;
    const old = this.previous.get(run.run);
    const acc = projectItems(run);
    let items = shareItems(old?.items ?? [], acc.items);
    let gates = (run.gates ?? []).map(gate => this.projectRun(gate));
    if (old && sameList(items, old.items)) items = old.items as Item[];
    if (old && sameList(gates, old.gates)) gates = old.gates as RunView[];
    const candidate = { run: run.run, header: run.header ?? `run ${run.run}`, model: run.model ?? '', effort: acc.effort,
      open: Boolean(run.open), items, gates };
    const view = old && sameRun(old, candidate) ? old : candidate;
    this.sources.set(run, view); this.previous.set(run.run, view);
    return view;
  }
}
export function countItems(runs: readonly RunView[]): number {
  return runs.reduce((count, run) => count + run.items.length + countItems(run.gates), 0);
}
