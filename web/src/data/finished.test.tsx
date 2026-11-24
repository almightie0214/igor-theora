import { act, render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ApiClient } from './api';
import { ConsoleDataProvider, useFinishedHeads } from './context';
import { ConsoleStore } from './store';
import { Requests, base } from './test-helpers';

it.each([
  ['hide', false], ['unmount', false], ['hide', true], ['unmount', true],
] as const)('releases a queued summary demand on %s while preserving other consumers (%s)', async (close, survivingSummary) => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true); store.base(base());
  function Consumer({ summary = false, visible = true, id }: { summary?: boolean; visible?: boolean; id: string }) {
    const heads = useFinishedHeads('A', summary, visible);
    return <span data-testid={id}>{heads.rows?.[0].id ?? 'unloaded'}</span>;
  }
  render(<ConsoleDataProvider store={store}><Consumer id="plain" /></ConsoleDataProvider>);
  const rich = render(<ConsoleDataProvider store={store}><Consumer id="closing" summary /></ConsoleDataProvider>);
  if (survivingSummary) render(<ConsoleDataProvider store={store}><Consumer id="survivor" summary /></ConsoleDataProvider>);
  expect(requests.calls).toHaveLength(1);
  if (close === 'unmount') rich.unmount();
  else rich.rerender(<ConsoleDataProvider store={store}><Consumer id="closing" summary visible={false} /></ConsoleDataProvider>);
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  await act(async () => requests.calls[0].reply({ goals: [{ id: 'plain' }] }));
  expect(screen.getByTestId('plain').textContent).toBe('plain');
  expect(requests.calls).toHaveLength(survivingSummary ? 2 : 1);
  if (survivingSummary) {
    expect(requests.calls[1].path).toContain('summary=1');
    await act(async () => requests.calls[1].reply({ goals: [{ id: 'rich', summary: 'full' }] }));
    expect(screen.getByTestId('survivor').textContent).toBe('rich');
  }
});

it('keys finished heads by source, rev and summary, reuses cached reads, and finishes in-flight reads before following up on rev changes', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true); store.base(base()); store.base(base('B'));
  const a = store.finished.load('A'), same = store.finished.load('A'), b = store.finished.load('B');
  expect(requests.calls).toHaveLength(2);
  requests.calls[0].reply({ goals: [{ id: 'done', title: 'A' }] });
  requests.calls[1].reply({ goals: [{ id: 'done', title: 'B' }] });
  await Promise.all([a, same, b]);
  expect(store.finished.get('B').rows![0].title).toBe('B');
  store.tables({ project: 'A', tables: ['tasks'] });
  await store.finished.load('A'); expect(requests.calls).toHaveLength(2);
  const rich = store.finished.load('A', true);
  expect(requests.calls[2].path).toBe('/api/project-board?finished=1&summary=1&project=A');
  store.rows({ source: 'A', finished: { rev: 'two', goals: 1 } });
  const mid = store.finished.load('A');
  store.rows({ source: 'A', finished: { rev: 'three', goals: 1 } });
  const newer = store.finished.load('A');
  expect(requests.calls).toHaveLength(3);
  expect(requests.calls[2].init.signal?.aborted).toBe(false);
  requests.calls[2].reply({ goals: [{ id: 'old', summary: 'stale' }] }); await rich;
  expect(requests.calls).toHaveLength(4);
  expect(requests.calls[3].path).toBe('/api/project-board?finished=1&project=A');
  // While the follow-up reads, get retains the last response of each form.
  expect(store.finished.get('A')).toMatchObject({ rows: [{ id: 'old', summary: 'stale' }], loading: true });
  expect(store.finished.get('A', true)).toMatchObject({ rows: [{ id: 'old', summary: 'stale' }], loading: true });
  requests.calls[3].reply({ goals: [{ id: 'new' }] }); await Promise.all([mid, newer]);
  expect(requests.calls).toHaveLength(4);
  expect(store.finished.get('A').rows).toEqual([{ id: 'new' }]);
  expect(store.finished.get('A', true).rows).toBeUndefined();
  expect(store.finished.get('B').rows![0].title).toBe('B');
});

it('serves both summary and plain consumers with one GET when summary leads for a rev', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true); store.base(base());
  const demand = new AbortController();
  const rich = store.finished.load('A', true, demand.signal);
  const plain = store.finished.load('A', false);
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].path).toBe('/api/project-board?finished=1&summary=1&project=A');
  requests.calls[0].reply({ goals: [{ id: 'done', summary: 'full' }] });
  await Promise.all([rich, plain]);
  expect(requests.calls).toHaveLength(1);
  expect(store.finished.get('A').rows).toEqual([{ id: 'done', summary: 'full' }]);
  expect(store.finished.get('A', true).rows).toEqual([{ id: 'done', summary: 'full' }]);
  // Even after the summary consumer leaves, a plain consumer reuses the same rev without a second GET.
  demand.abort();
  await store.finished.load('A', false);
  expect(requests.calls).toHaveLength(1);
});

it('does not read while hidden, keeps retryable failures, and upgrades an in-flight summary request once', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.base(base()); await store.finished.load('A'); expect(requests.calls).toHaveLength(0);
  store.setVisible(true);
  const first = store.finished.load('A'), rich = store.finished.load('A', true);
  requests.calls[0].reply({ goals: [{ id: 'done' }] });
  await first;
  expect(requests.calls).toHaveLength(2);
  requests.calls[1].reply({ error: 'failed' }, 500); await rich;
  expect(store.finished.get('A', true).error?.kind).toBe('server');
  const retry = store.finished.load('A', true);
  store.setVisible(false);
  expect(requests.calls[2].init.signal?.aborted).toBe(true);
  requests.calls[2].reply({ goals: [{ id: 'late' }] }); await retry;
  expect(store.finished.get('A').loading).toBe(false);
  store.setVisible(true);
  const again = store.finished.load('A', true);
  requests.calls[3].reply({ goals: [{ id: 'done', summary: 'rich' }] }); await again;
  expect(store.finished.get('A', true).rows![0].summary).toBe('rich');
});

it('loads finished headers only for a visible consumer and observes rev changes', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true); store.base(base());
  function Consumer({ visible }: { visible: boolean }) {
    const heads = useFinishedHeads('A', false, visible);
    return <span>{heads.rows?.[0].id ?? 'unloaded'}</span>;
  }
  const view = render(<ConsoleDataProvider store={store}><Consumer visible={false} /></ConsoleDataProvider>);
  expect(requests.calls).toHaveLength(0);
  view.rerender(<ConsoleDataProvider store={store}><Consumer visible /></ConsoleDataProvider>);
  await act(async () => requests.calls[0].reply({ goals: [{ id: 'first' }] }));
  expect(screen.getByText('first')).toBeTruthy();
  act(() => store.rows({ source: 'A', finished: { rev: 'two', goals: 1 } }));
  expect(requests.calls).toHaveLength(2);
  await act(async () => requests.calls[1].reply({ goals: [{ id: 'second' }] }));
  expect(screen.getByText('second')).toBeTruthy();
});
