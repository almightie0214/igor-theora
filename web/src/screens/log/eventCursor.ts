import type { Event } from './types';

export type EventCursor = { events: readonly Event[]; count: number; tail?: Event; after: number };
export function eventBatch(previous: EventCursor | undefined, events: readonly Event[]) {
  if (previous?.events === events) return { cursor: previous, added: [], reset: false };
  // LogStore merges immutable events in seq order. An unchanged boundary means
  // only a suffix was added; a gap insertion/replacement requires a rebuild.
  if (previous && events.length >= previous.count &&
      (previous.count === 0 || events[previous.count - 1] === previous.tail) &&
      (events.length === previous.count || events[previous.count].seq > previous.after)) {
    const added = events.slice(previous.count);
    return { cursor: cursor(events), added, reset: false };
  }
  const added = [...new Map(events.map(event => [event.seq, event])).values()].sort((a, b) => a.seq - b.seq);
  return { cursor: cursor(events), added, reset: true };
}
function cursor(events: readonly Event[]): EventCursor {
  const tail = events.at(-1);
  return { events, count: events.length, tail, after: tail?.seq ?? 0 };
}
