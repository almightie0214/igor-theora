import { act, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ApiClient } from './api';
import { ConsoleDataProvider, useDataSelector, useHomeEngine, usePanelRevision, useTaskLog } from './context';
import { ConsoleEvents } from './events';
import { ConsoleStore, homeEngine, panelRevision } from './store';
import { Requests, Stream, VisibilityState, base } from './test-helpers';

it.each(['tasks', 'goals', 'graph_tasks'] as const)('applies base → keyed %s/deletions → log → tables independently per source', key => {
  const store = new ConsoleStore();
  store.base({ sources: base().sources.map(source => ({ ...source, snapshot: { ...source.snapshot, [key]: source.snapshot.tasks } })) });
  store.base(base('B', 900));
  const before = store.getSnapshot(), first = before.sources.A[key]![0];
  store.rows({ source: 'A', [key]: [{ goal: 'g', id: 'new', seq: 3 }], removed: { [key]: [{ goal: 'g2', id: 't' }] }, project: { name: 'Renamed' } });
  expect(store.getSnapshot().sources.A[key]).toEqual([first, { goal: 'g', id: 'new', seq: 3 }]);
  expect(store.getSnapshot().sources.A[key]![0]).toBe(first);
  expect(store.getSnapshot().sources.A.project?.name).toBe('Renamed');
  expect(store.getSnapshot().sources.B).toBe(before.sources.B);
  expect(store.getSnapshot().sources.A.engine).toBe(before.sources.A.engine);
  const moved = store.getSnapshot().sources.A[key]![1];
  store.rows({ source: 'A', removed: { [key]: [{ goal: 'g', id: 't' }] } });
  expect(store.getSnapshot().sources.A[key]![0]).toBe(moved);
  store.log({ project: 'B', goal: 'g', task: 't', runs: [], after: 901 });
  store.tables({ project: 'B', tables: ['usage', 'tasks'] });
  expect(panelRevision(store.getSnapshot(), 'A', ['tasks'])).toBe(panelRevision(before, 'A', ['tasks']));
  expect(panelRevision(store.getSnapshot(), 'B', ['tasks'])).not.toBe(panelRevision(before, 'B', ['tasks']));
  expect(store.getSnapshot().cursors).toEqual({ A: 50, B: 900 });
  store.rows({ source: 'B', engine: { state: 'stopped' } });
  expect(homeEngine(store.getSnapshot())?.state).toBe('running');
  store.rows({ source: 'unknown', tasks: [] });
  expect(store.getSnapshot().sources.unknown).toBeUndefined();
});

it('shares equal base subtrees while every base advances panel resynchronization', () => {
  const store = new ConsoleStore(); store.base(base());
  const previous = store.getSnapshot();
  store.base(base());
  expect(store.getSnapshot().sources.A).toBe(previous.sources.A);
  expect(panelRevision(store.getSnapshot(), 'A', ['login'])).not.toBe(panelRevision(previous, 'A', ['login']));
  store.rows({ source: 'A', tasks: [{ goal: 'g', id: 't', seq: 1, title: 'Changed' }] });
  expect(store.getSnapshot().sources.A.tasks![1]).toBe(previous.sources.A.tasks![1]);
});

it('does not render subscribers to unchanged slices and keeps an editing consumer mounted', () => {
  const store = new ConsoleStore(); store.base(base());
  const counts = { row: 0, engine: 0, panels: 0 };
  function RowConsumer() {
    counts.row++;
    const row = useDataSelector(state => state.sources.A.tasks![0]);
    return <><span>{String(row.title)}</span><input aria-label="draft" defaultValue="draft" /></>;
  }
  function EngineConsumer() { counts.engine++; const engine = useHomeEngine(); return <span>{engine?.state}</span>; }
  function PanelConsumer() { counts.panels++; usePanelRevision('A', ['usage']); return null; }
  render(<ConsoleDataProvider store={store}><RowConsumer /><EngineConsumer /><PanelConsumer /></ConsoleDataProvider>);
  const input = screen.getByLabelText('draft') as HTMLInputElement;
  input.value = 'typing'; input.focus(); input.setSelectionRange(2, 3);
  act(() => store.rows({ source: 'A', tasks: [{ goal: 'g2', id: 't', seq: 2, title: 'Different' }] }));
  expect(counts).toEqual({ row: 1, engine: 1, panels: 1 });
  act(() => store.tables({ project: 'A', tables: ['usage'] }));
  expect(counts).toEqual({ row: 1, engine: 1, panels: 2 });
  act(() => store.base(base()));
  expect(counts).toEqual({ row: 1, engine: 1, panels: 3 });
  act(() => store.rows({ source: 'A', tasks: [{ goal: 'g', id: 't', seq: 1, title: 'Updated' }] }));
  expect(counts).toEqual({ row: 2, engine: 1, panels: 3 });
  expect(screen.getByText('Updated')).toBeTruthy();
  expect(document.activeElement).toBe(input);
  expect(input.value).toBe('typing'); expect(input.selectionStart).toBe(2);
});

describe('visible connection lifecycle', () => {
  it('starts only when visible, closes all sources on hide, and restores identical-base panel signals', () => {
    const store = new ConsoleStore(), visibility = new VisibilityState(), streams: Stream[] = [];
    visibility.hidden = true;
    const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
    events.setSources(['A', 'B']); const stop = events.start();
    expect(streams).toHaveLength(0);
    visibility.show(true);
    expect(streams[0].path).toBe('/events');
    streams[0].emit('base', base());
    expect(streams[1].path).toBe('/events?project=B');
    streams[1].emit('base', base('B'));
    const signal = panelRevision(store.getSnapshot(), 'B', ['settings']);
    visibility.show(false);
    expect(streams.every(stream => stream.closed)).toBe(true);
    const old = store.getSnapshot();
    streams[0].emit('rows', { source: 'A', tasks: [] });
    expect(store.getSnapshot()).toBe(old);
    visibility.show(true);
    expect(streams).toHaveLength(4);
    streams[2].emit('base', base()); streams[3].emit('base', base('B'));
    expect(panelRevision(store.getSnapshot(), 'B', ['settings'])).not.toBe(signal);
    events.setSources(['A', 'B', 'C']);
    expect(streams[3].closed).toBe(true);
    expect(streams[4].path).toBe('/events?project=B%2CC');
    stop(); expect(streams[4].closed).toBe(true);
    visibility.show(true); expect(streams).toHaveLength(5);
  });
  it('tracks primary and per-source SSE error observations and clears them when each source responds', () => {
    const store = new ConsoleStore(), visibility = new VisibilityState(), streams: Stream[] = [];
    const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
    const stop = events.start();
    streams[0].dispatchEvent(new Event('error'));
    expect(store.getSnapshot().primaryStreamError).toBe(true);
    events.setSources(['A', 'B']);
    streams[0].emit('base', base('A'));
    expect(store.getSnapshot().primaryStreamError).toBe(false);
    expect(store.getSnapshot().currentBase).toBe(1);
    expect(streams[1].path).toBe('/events?project=B');
    streams[1].dispatchEvent(new Event('error'));
    expect(store.getSnapshot().streamErrors).toEqual({ B: true });
    streams[1].emit('base', base('B'));
    expect(store.getSnapshot().streamErrors).toEqual({});
    visibility.show(false);
    streams[1].dispatchEvent(new Event('error'));
    expect(store.getSnapshot().streamErrors).toEqual({});
    stop();
  });
  it('opens only the visible log consumer and aborts its gap read on hide', async () => {
    const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
    const visibility = new VisibilityState(), streams: Stream[] = [];
    const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
    const stop = events.start();
    function Consumer({ visible }: { visible: boolean }) {
      const log = useTaskLog({ project: 'B', goal: 'g', task: 't' }, visible);
      return <span>{log.after}</span>;
    }
    const view = render(<ConsoleDataProvider store={store} events={events}><Consumer visible={false} /></ConsoleDataProvider>);
    events.setSources(['B']);
    act(() => { streams[0].emit('base', base()); streams[1].emit('base', base('B')); });
    expect(requests.calls).toHaveLength(0);
    view.rerender(<ConsoleDataProvider store={store} events={events}><Consumer visible /></ConsoleDataProvider>);
    expect(requests.calls).toHaveLength(1);
    await act(async () => visibility.show(false));
    expect(requests.calls[0].init.signal?.aborted).toBe(true);
    await act(async () => requests.calls[0].reply([]));
    expect(screen.getByText('0')).toBeTruthy();
    stop();
  });
});

it('separates malformed SSE JSON from valid JSON apply failures without partial apply, GETs, or retries, and applies the next valid frame', () => {
  const requests = new Requests();
  const store = new ConsoleStore(new ApiClient(requests.fetch)), visibility = new VisibilityState();
  const streams: Stream[] = [];
  const events = new ConsoleEvents(store, path => { const s = new Stream(path); streams.push(s); return s; }, visibility);
  const stop = events.start();
  events.setSources(['A', 'B']);
  streams[0].emit('base', base('A'));
  streams[1].emit('base', base('B'));
  const beforeSnapshot = JSON.stringify(store.getSnapshot().sources);

  for (const name of ['base', 'rows', 'log', 'tables'] as const) {
    const target = name === 'tables' ? streams[1] : streams[0];
    target.dispatchEvent(new MessageEvent(name, { data: '{"private":"sse-body-secret' }));
    const state = store.api.errors.getSnapshot();
    expect(state.area?.error.kind).toBe('json');
    expect(state.area?.error.message).toContain(`SSE /events ${name}`);
    expect(state.area?.error.message).toContain('SyntaxError');
    expect(state.area?.error.message).not.toMatch(/sse-body-secret|project=/);
    expect(state.notices.at(-1)?.error.message).toBe(state.area?.error.message);
    expect(JSON.stringify(store.getSnapshot().sources)).toBe(beforeSnapshot);
  }
  expect(requests.calls).toHaveLength(0);

  // Valid JSON whose apply fails must not carry the JSON / SSE /events parsing label.
  for (const [name, payload] of [['rows', { source: 'A', tasks: {} }], ['base', { sources: null }]] as const) {
    streams[0].emit(name, payload);
    const state = store.api.errors.getSnapshot();
    expect(state.area?.error.message.length).toBeGreaterThan(0);
    expect(state.area?.error.message).not.toMatch(/JSON ·|SSE \/events/);
    expect(state.notices.at(-1)?.error.message).toBe(state.area?.error.message);
    expect(JSON.stringify(store.getSnapshot().sources)).toBe(beforeSnapshot);
  }

  streams[0].emit('rows', { source: 'A', tasks: [{ goal: 'g', id: 't', seq: 1, title: 'After bad frame' }] });
  expect(store.getSnapshot().sources.A.tasks?.[0].title).toBe('After bad frame');
  streams[0].emit('ui', null); expect(store.getSnapshot().uiRestart).toBe(1);
  stop();
});
