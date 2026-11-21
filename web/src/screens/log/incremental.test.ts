import { beforeEach, expect, it } from 'vitest';
import { applyDetailLanguage } from '../detail/detail-test-fixture';
import { ContinuationIndex } from './continuation';
import { LogProjection } from './project';
import { event, run } from './test-fixture';
import type { Event, EventRow, Run } from './types';

beforeEach(() => applyDetailLanguage());

function observedHistory(size: number) {
  let reads = 0;
  const events: Event[] = [];
  for (let index = 0; index < size; index++) {
    const seq = index * 2 + 2;
    for (const item of [event(seq, 'tool_call', { label: 'read_file', call: `c${index}`, text: `file${index}` }),
      event(seq + 1, 'tool_result', { call: `c${index}`, result: `read${index}`, tone: 'ok' })]) {
      const kind = item.kind;
      Object.defineProperty(item, 'kind', { enumerable: true, get() { reads++; return kind; } });
      events.push(item);
    }
  }
  return { events, reads: () => reads, clear: () => { reads = 0; } };
}
it('processes only appended events and indexed results while preserving history through gap insertions and duplicate refill', () => {
  const history = observedHistory(200), projector = new LogProjection(), links = new ContinuationIndex();
  const events = [...history.events,
    event(1001, 'model_request', { at: '2026-01-01T00:00:00Z', effort: 'high' }),
    event(1002, 'model_response', { calls: 1, model: 'm', usage: 'live usage' }),
    event(1003, 'tool_call', { label: 'read_file', call: 'live', text: 'live.ts', more: true }),
  ];
  const ended = run(10, history.events, { open: false }), initial = run(20, events, { gates: [run(21, history.events, { open: false })] });
  const before = projector.project([ended, initial]); links.from(ended); links.from(initial);
  history.clear();
  const result = event(1004, 'tool_result', { call: 'live', result: 'live result', tone: 'ok' });
  const updated = { ...initial, events: [...events, result] };
  const paired = projector.project([ended, updated]); links.from(ended); links.from(updated);
  expect(history.reads()).toBe(0);
  expect(paired[0]).toBe(before[0]); expect(paired[1].gates).toBe(before[1].gates);
  expect(paired[1].items[0]).toBe(before[1].items[0]);
  expect(paired[1].items.at(-1)).toMatchObject({ seq: 1004, usage: 'live usage · 2초', result: { result: 'live result' } });
  const commentary = [event(1005, 'note', { design_stream: 'commentary', op: 'begin', request: 1, item: 1, text: 'first' }),
    event(1006, 'note', { design_stream: 'commentary', op: 'append', request: 1, item: 1, text: ' second' })];
  const appended = { ...updated, events: [...updated.events, ...commentary] };
  const live = projector.project([ended, appended]); links.from(appended);
  expect(history.reads()).toBe(0);
  expect(live[1].items.at(-1)).toMatchObject({ commentary: 'first second' });
  // A gap can insert older events. Rebuild once, preserving per-key row identity.
  const gap = { ...appended, events: [event(1, 'note', { text: 'gap' }), ...appended.events] };
  const refilled = projector.project([ended, gap]); links.from(gap);
  expect(history.reads()).toBeGreaterThan(0);
  expect(refilled[1].items[1]).toBe(before[1].items[0]);
  expect(refilled[1].items.filter(item => 'event' in item && item.seq === 1004)).toHaveLength(1);
  const duplicate = { ...gap, events: [...gap.events, result, commentary[1]] };
  const deduped = projector.project([ended, duplicate]);
  expect(deduped[1].items).toBe(refilled[1].items);
  expect((deduped[1].items[1] as EventRow).result?.result).toBe('read0');
});
it('caches absent and present continuation links for ended and growing runs, including malformed links', () => {
  const history = observedHistory(100), links = new ContinuationIndex();
  let eventLists = 0;
  const ended: Run = { ...run(1, [], { open: false }), get events() { eventLists++; return history.events; } };
  const initial = run(2, history.events);
  expect(links.from(ended)).toBeUndefined(); expect(links.from(initial)).toBeUndefined();
  history.clear(); const listsAfterFirst = eventLists;
  const linked = { ...initial, events: [...initial.events, event(1001, 'note', { label: 'continued_from', text: '1' })] };
  expect(links.from(linked)).toBe(1); expect(links.from(ended)).toBeUndefined();
  const appended = { ...linked, events: [...linked.events, event(1002, 'note')] };
  expect(links.from(appended)).toBe(1); expect(links.from(ended)).toBeUndefined();
  expect(history.reads()).toBe(0); expect(eventLists).toBe(listsAfterFirst);
  for (const text of ['0', '-1', '1.2', 'bad', '9007199254740992']) {
    expect(links.from(run(3, [event(1, 'note', { label: 'continued_from', text })]))).toBeUndefined();
  }
});
