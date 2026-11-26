import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { RoutedApp } from '../app/RoutedApp';
import { useConsoleData, useDataSelector, ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore } from '../data';
import type { Route, ScreenProps } from '../app/route';
import { useExecution } from '../screens/detail/ExecutionControls';
import { Requests } from '../data/test-helpers';
import { ShellServices } from './ShellServices';

it('uses one injected store/events pair through navigation, preserves input on rows, and cleans up on unmount', async () => {
  const store = new ConsoleStore(new ApiClient(async path => {
    if (path === '/api/quotas') return new Response('[]');
    if (path !== '/api/projects') throw new Error('Unexpected request: ' + path);
    return new Response(JSON.stringify({ projects: [{ id: 'Startup', name: 'Alpha' }] }));
  }));
  const streams: EventTarget[] = [];
  let closed = 0;
  const events = new ConsoleEvents(store, () => {
    const stream = Object.assign(new EventTarget(), { close() { closed++; } });
    streams.push(stream); return stream;
  });
  const seen = new Set<ConsoleStore>(), owners = new Set<ReturnType<typeof useExecution>>();
  function Decisions({ address }: ScreenProps) {
    seen.add(useConsoleData()); owners.add(useExecution());
    const name = useDataSelector(state => state.sources[state.currentProject]?.project?.name ?? 'pending');
    return <main><h1>{name}</h1><p>Selected {address.project}</p><label>Draft<input /></label><a href="/usage">report</a></main>;
  }
  function Usage() { owners.add(useExecution()); return <main><h1>Usage fixture</h1></main>; }
  const routes: Route[] = [
    { name: 'decisions', paths: ['/decisions'], Screen: Decisions },
    { name: 'usage', paths: ['/usage'], Screen: Usage },
  ];
  window.history.replaceState(null, '', '/decisions');
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><RoutedApp routes={routes} /></ConsoleDataProvider>);
  expect(streams.length).toBe(1);
  await act(async () => streams[0].dispatchEvent(new MessageEvent('base', { data: JSON.stringify({
    sources: [{ current: true, project: 'Startup', after: 1, snapshot: { project: { name: 'Alpha' } } }],
  }) })));
  expect(screen.getByText('Selected Startup')).toBeTruthy();
  const user = userEvent.setup();
  const draft = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  await user.type(draft, 'unsent'); draft.setSelectionRange(1, 3);
  await act(async () => streams[0].dispatchEvent(new MessageEvent('rows', { data: JSON.stringify({
    source: 'Startup', project: { name: 'Alpha updated' },
  }) })));
  expect(screen.getByRole('heading', { name: 'Alpha updated' })).toBeTruthy();
  expect(screen.getByRole('textbox', { name: 'Draft' })).toBe(draft); expect(document.activeElement).toBe(draft);
  expect(draft.value).toBe('unsent'); expect(draft.selectionStart).toBe(1);
  await user.click(screen.getByRole('link', { name: 'report' }));
  expect(screen.getByRole('heading', { name: 'Usage fixture' })).toBeTruthy();
  expect(streams.length).toBe(1); expect(closed).toBe(0); expect([...seen]).toEqual([store]); expect(owners.size).toBe(1);
  mounted.unmount(); stop(); expect(closed).toBe(1); expect(store.getSnapshot().visible).toBe(false);
  window.history.replaceState(null, '', '/');
});
function observedStore() {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const subscribe = store.subscribe; let count = 0;
  store.subscribe = listener => {
    count++; const stop = subscribe(listener);
    return () => { count--; stop(); };
  };
  return { store, requests, subscriptions: () => count };
}
function ExecutionProbe() {
  const owner = useExecution();
  const target = { project: 'A', goal: 'g', id: 't', execution_control: { available: true, generation: 1 } };
  return <><output>{owner.decorate(target).execution_pending || 'idle'}</output>
    <button onClick={() => { void owner.command(target, 'start'); }}>Start</button></>;
}
it('isolates a replacement data context from pending and late commands and releases old and unmounted subscriptions', async () => {
  const first = observedStore(), second = observedStore(), user = userEvent.setup();
  const tree = (store: ConsoleStore) => <ConsoleDataProvider store={store}><ShellServices><ExecutionProbe /></ShellServices></ConsoleDataProvider>;
  const mounted = render(tree(first.store));
  await user.click(screen.getByRole('button', { name: 'Start' }));
  await waitFor(() => expect(first.requests.calls).toHaveLength(1)); expect(screen.getByRole('status').textContent).toBe('start');
  expect(first.subscriptions()).toBeGreaterThan(0);
  mounted.rerender(tree(second.store));
  expect(first.subscriptions()).toBe(0); expect(second.subscriptions()).toBeGreaterThan(0);
  expect(screen.getByRole('status').textContent).toBe('idle');
  await act(async () => first.requests.calls[0].reply({ project: 'A', accepted: true, generation: 99, control: { available: true, generation: 99 } }));
  expect(screen.getByRole('status').textContent).toBe('idle');
  await user.click(screen.getByRole('button', { name: 'Start' })); await waitFor(() => expect(second.requests.calls).toHaveLength(1));
  expect(JSON.parse(String(second.requests.calls[0].init.body)).expected_generation).toBe(1);
  await act(async () => second.requests.calls[0].reply({ project: 'A', accepted: true, generation: 2 }));
  mounted.unmount(); expect(first.subscriptions()).toBe(0); expect(second.subscriptions()).toBe(0);
});
