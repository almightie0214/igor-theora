import { t } from '../../app/language';
import { foldItems } from '../chat/stream';
import type { StreamItem } from '../chat/types';
import { resultTools } from './format';
import type { Event, EventRow, Item } from './types';

type Model = { event: Event; usage: string };
export type Accumulator = {
  items: Map<string, Item>; revision: number; request?: Event; refresh?: Event; model: string; effort: string; pending?: Model;
  calls: Map<string, Set<string>>; unpaired: Map<string, EventRow>; lastEvent?: string;
  commentary: Map<string, { key: string; item: StreamItem }>;
};
export function accumulator(): Accumulator {
  return { items: new Map(), revision: 0, model: '', effort: '', calls: new Map(), unpaired: new Map(), commentary: new Map() };
}
function row(event: Event, usage = ''): EventRow {
  return { key: `event:${event.seq}`, event, seq: event.seq, more: Boolean(event.more), usage, usageTitle: event.usage_title ?? '' };
}
function put(acc: Accumulator, item: Item) { acc.items.set(item.key, item); acc.revision++; }
function append(acc: Accumulator, next: EventRow) {
  put(acc, next); acc.lastEvent = next.key;
  if (next.event.kind !== 'tool_call') return;
  acc.unpaired.set(next.key, next);
  const call = next.event.call;
  if (!call) return;
  let queue = acc.calls.get(call);
  if (!queue) { queue = new Set(); acc.calls.set(call, queue); }
  queue.add(next.key);
}
function duration(event: Event, request?: Event) {
  const seconds = Math.max(0, Math.round((Date.parse(event.at ?? '') - Date.parse(request?.at ?? '')) / 1000));
  return (event.usage ?? '') + (Number.isFinite(seconds) ? ` · ${t('{0}초', seconds)}` : '');
}
function modelRow(model: Model, label: string, text: string) {
  return row({ ...model.event, label, text, more: true }, model.usage);
}
export function flush(acc: Accumulator) {
  if (!acc.pending) return;
  append(acc, modelRow(acc.pending, '모델', t('(호출 {0}개)', acc.pending.event.calls ?? 0)));
  acc.pending = undefined;
}
function annotateModel(acc: Accumulator, event: Event) {
  if (acc.model && acc.model !== event.model) append(acc, {
    ...row({ ...event, label: '모델 전환', text: `${acc.model} · ${event.model}`, more: false }), key: `switch:${event.seq}`,
  });
  acc.model = event.model ?? '';
  if (event.served?.length) append(acc, {
    ...row({ ...event, label: '응답 모델', text: `${event.requested_model} · ${event.served.join(', ')}`, more: false }), key: `served:${event.seq}`,
  });
}
function applyModel(acc: Accumulator, event: Event) {
  if (event.refresh) {
    if (event.kind === 'model_request') acc.refresh = event;
    else {
      append(acc, modelRow({ event, usage: duration(event, acc.refresh) }, '캐시 갱신', ''));
      acc.refresh = undefined;
    }
    return;
  }
  if (event.kind === 'model_request') {
    if (event.inputs?.length) append(acc, row({ ...event, more: true }));
    acc.request = event; acc.effort = event.effort ?? ''; return;
  }
  flush(acc); annotateModel(acc, event);
  const pending = { event, usage: duration(event, acc.request) };
  acc.request = undefined;
  if (event.message || event.calls === 0) append(acc, modelRow(pending, '모델', event.message || t('(빈 응답)')));
  else acc.pending = pending;
}
function claimCall(acc: Accumulator, event: Event): EventRow | undefined {
  let key: string | undefined;
  if (event.call) {
    const queue = acc.calls.get(event.call);
    key = queue?.values().next().value;
    if (key) queue?.delete(key);
    if (!queue?.size) acc.calls.delete(event.call);
  } else if (acc.lastEvent) {
    const last = acc.unpaired.get(acc.lastEvent);
    if (last && !last.event.call) key = last.key;
  }
  if (!key) return;
  const claimed = acc.unpaired.get(key);
  acc.unpaired.delete(key);
  return claimed;
}
function applyResult(acc: Accumulator, event: Event) {
  const paired = claimCall(acc, event);
  if (!paired) { append(acc, row(event)); return; }
  const seq = event.tone === 'error' || resultTools.includes(paired.event.label ?? '') ? event.seq : paired.seq;
  put(acc, { ...paired, result: event, seq });
}
function commentary(acc: Accumulator, event: Event) {
  const id = JSON.stringify([event.request, event.attempt, event.item]), previous = acc.commentary.get(id);
  const [item] = foldItems(previous ? [previous.item] : [], [{
    seq: event.seq, request: Number(event.request), attempt: Number(event.attempt), item: Number(event.item), kind: 'commentary',
    op: String(event.op), text: String(event.text ?? ''), truncated: event.truncated === true,
  }]);
  if (!item) {
    if (previous) { acc.items.delete(previous.key); acc.commentary.delete(id); acc.revision++; }
    return;
  }
  const key = previous?.key ?? `commentary:${event.seq}`;
  acc.commentary.set(id, { key, item });
  put(acc, { key, commentary: item.text, truncated: Boolean(item.truncated) });
}
export function applyEvent(acc: Accumulator, event: Event) {
  if (event.design_stream === 'commentary') { commentary(acc, event); return; }
  if (event.design_stream === true) return;
  if (event.kind === 'model_request' || event.kind === 'model_response') { applyModel(acc, event); return; }
  if (event.kind === 'tool_result') { applyResult(acc, event); return; }
  const next = row(event);
  if (event.kind === 'tool_call' && acc.pending) {
    next.usage = acc.pending.usage; next.usageTitle = acc.pending.event.usage_title ?? ''; acc.pending = undefined;
  }
  append(acc, next);
}
