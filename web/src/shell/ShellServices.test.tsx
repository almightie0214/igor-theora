import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { RoutedApp } from '../app/RoutedApp';
import { useConsoleData, useDataSelector, ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore } from '../data';
import type { Route, ScreenProps } from '../app/route';

it('uses one injected store/events pair through navigation, preserves input on rows, and cleans up on unmount', async () => {
  const store = new ConsoleStore(new ApiClient(async path => {
    if (path !== '/api/projects') throw new Error('Unexpected request: ' + path);
    return new Response(JSON.stringify({ projects: [{ id: 'Startup', name: 'Alpha' }] }));
  }));
  const streams: EventTarget[] = [];
  let closed = 0;
  const events = new ConsoleEvents(store, () => {
    const stream = Object.assign(new EventTarget(), { close() { closed++; } });
    streams.push(stream); return stream;
  });
  const seen = new Set<ConsoleStore>();
  function Decisions({ address }: ScreenProps) {
    seen.add(useConsoleData());
    const name = useDataSelector(state => state.sources[state.currentProject]?.project?.name ?? 'pending');
    return <main><h1>{name}</h1><p>Selected {address.project}</p><label>Draft<input /></label><a href="/usage">report</a></main>;
  }
  const routes: Route[] = [
    { name: 'decisions', paths: ['/decisions'], Screen: Decisions },
    { name: 'usage', paths: ['/usage'], Screen: () => <main><h1>Usage fixture</h1></main> },
  ];
  window.history.replaceState(null, '', '/decisions');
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
  expect(streams.length).toBe(1); expect(closed).toBe(0); expect([...seen]).toEqual([store]);
  mounted.unmount(); expect(closed).toBe(1); expect(store.getSnapshot().visible).toBe(false);
  window.history.replaceState(null, '', '/');
});
