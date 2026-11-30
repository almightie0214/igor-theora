import { t } from '../../app/language';
import type { LogEvent } from '../../data';
import { foldItems } from './stream';
import type { StreamEvent, StreamItem } from './types';

export function elapsed(start?: string, end = Date.now()) {
  const seconds = Math.max(0, Math.floor((end - Date.parse(start ?? '')) / 1000));
  if (!Number.isFinite(seconds)) return '—';
  if (seconds >= 3600) return t('{0}시간 {1}분', Math.floor(seconds / 3600), Math.floor(seconds % 3600 / 60));
  if (seconds >= 60) return t('{0}분 {1}초', Math.floor(seconds / 60), seconds % 60);
  return t('{0}초', seconds);
}
type WorkRow = { kind: 'event'; key: string; event: LogEvent }
  | { kind: 'commentary'; key: string; item: StreamItem };
function commentaryEvent(event: LogEvent): StreamEvent {
  return { seq: event.seq, request: Number(event.request), attempt: Number(event.attempt), item: Number(event.item),
    kind: 'commentary', op: String(event.op), text: String(event.text ?? ''), truncated: event.truncated === true };
}
/** Keep an item's first position among tool rows while its later deltas update it.
 * Rebuilding from the stored log also works for closed runs and cursor gap refills. */
export function workRows(events: readonly LogEvent[]): readonly WorkRow[] {
  const ordered = [...new Map(events.map(event => [event.seq, event])).values()].sort((a, b) => a.seq - b.seq);
  const rows = new Map<string, WorkRow>();
  for (const event of ordered) {
    if (event.design_stream === 'commentary') {
      const key = JSON.stringify([event.request, event.attempt, event.item]), previous = rows.get(key);
      const before = previous?.kind === 'commentary' ? [previous.item] : [];
      const [item] = foldItems(before, [commentaryEvent(event)]);
      if (!item) rows.delete(key);
      else rows.set(key, { kind: 'commentary', key: previous?.key ?? `commentary:${event.seq}`, item });
    } else if (event.design_stream !== true) {
      const key = `event:${event.seq}`;
      rows.set(key, { kind: 'event', key, event });
    }
  }
  return [...rows.values()];
}
