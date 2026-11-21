import { validRun } from '../chat/RunWork';
import { eventBatch } from './eventCursor';
import type { EventCursor } from './eventCursor';
import type { Run } from './types';

type Link = { cursor: EventCursor; found: boolean; from?: number };
/** A missing continuation is cached too. Ended runs do not repeatedly search all
 * their events, and an open run inspects only events added since its last lookup. */
export class ContinuationIndex {
  private sources = new WeakMap<Run, Link>();
  private entries = new Map<number, Link>();
  from(run: Run): number | undefined {
    const cached = this.sources.get(run);
    if (cached) return cached.from;
    const previous = this.entries.get(run.run), batch = eventBatch(previous?.cursor, run.events);
    const link: Link = !batch.reset && previous ? { ...previous, cursor: batch.cursor }
      : { cursor: batch.cursor, found: false };
    if (!link.found) {
      const note = batch.added.find(event => event.kind === 'note' && event.label === 'continued_from');
      if (note) {
        link.found = true;
        const from = Number(note.text);
        if (validRun(from)) link.from = from;
      }
    }
    this.entries.set(run.run, link); this.sources.set(run, link);
    return link.from;
  }
}
