import { act, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { bootConsole } from './boot';
import { applyLanguage } from './language';
import { RoutedApp } from './RoutedApp';
import { base, deferred, Requests, Stream, VisibilityState } from '../data/test-helpers';

let cleanup: (() => void) | undefined;
afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  document.body.innerHTML = '';
  history.replaceState({}, '', '/');
});

function createRootHost() {
  const container = document.createElement('div');
  container.id = 'root';
  container.innerHTML = '<div class="boot-loading" role="status"><span aria-hidden="true"></span></div>';
  document.body.appendChild(container);
  return container;
}

it('opens /events before language loads and keeps a single primary connection after render', async () => {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }], t: id => id });
  history.replaceState({}, '', '/');
  const container = createRootHost();
  const load = deferred<void>();
  const visibility = new VisibilityState();
  const streams: Stream[] = [];
  const requests = new Requests();
  const boot = bootConsole({
    container,
    app: <RoutedApp routes={[{ name: 'home', paths: ['/'], Screen: () => <main><h1>Ready</h1></main> }]} />,
    load: () => load.promise,
    createEventSource: path => { const stream = new Stream(path); streams.push(stream); return stream; },
    visibility,
    fetch: requests.fetch,
  });
  cleanup = () => act(() => boot.stop());

  // /events is already open before language resolves and before React renders.
  expect(streams.map(stream => stream.path)).toEqual(['/events']);
  const initialStatus = within(container).getByRole('status');
  expect(initialStatus.textContent).toBe('');

  await act(async () => {
    load.resolve();
    await boot.ready;
  });

  await screen.findByRole('heading', { name: 'Ready' });
  expect(initialStatus.isConnected).toBe(false);
  // Rendering ConsoleDataProvider and ShellServices does not open a second /events stream.
  expect(streams.map(stream => stream.path)).toEqual(['/events']);
  // /api/projects starts on first render before first base arrives.
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));

  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    });
    streams[0].emit('base', base('A'));
  });
  // The same ConsoleEvents owner subscribes foreign sources once base identifies currentProject.
  await waitFor(() => expect(streams.map(stream => stream.path)).toEqual(['/events', '/events?project=B']));
  expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
});

it('does not open /events while the document is hidden and opens one when shown', async () => {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }], t: id => id });
  const container = createRootHost();
  const load = deferred<void>();
  const visibility = new VisibilityState();
  visibility.hidden = true;
  const streams: Stream[] = [];
  const requests = new Requests();
  const boot = bootConsole({
    container,
    app: <RoutedApp routes={[{ name: 'home', paths: ['/'], Screen: () => <main><h1>Hidden</h1></main> }]} />,
    load: () => load.promise,
    createEventSource: path => { const stream = new Stream(path); streams.push(stream); return stream; },
    visibility,
    fetch: requests.fetch,
  });
  cleanup = () => act(() => boot.stop());

  expect(streams).toHaveLength(0);
  await act(async () => {
    load.resolve();
    await boot.ready;
  });
  await screen.findByRole('heading', { name: 'Hidden' });
  expect(streams).toHaveLength(0);
  expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(0);

  await act(async () => visibility.show(true));
  expect(streams.map(stream => stream.path)).toEqual(['/events']);
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
});

it('closes the early /events connection and shows recovery UI when language loading fails', async () => {
  const container = createRootHost();
  let rejectLoad!: (error: unknown) => void;
  const loadPromise = new Promise<void>((_resolve, reject) => { rejectLoad = reject; });
  const visibility = new VisibilityState();
  const streams: Stream[] = [];
  const reported: unknown[] = [];
  const boot = bootConsole({
    container,
    app: <main />,
    load: () => loadPromise,
    createEventSource: path => { const stream = new Stream(path); streams.push(stream); return stream; },
    visibility,
    onError: error => reported.push(error),
  });
  cleanup = () => act(() => boot.stop());

  expect(streams).toHaveLength(1);
  expect(streams[0].closed).toBe(false);
  await act(async () => {
    rejectLoad(new Error('lang offline'));
    await boot.ready;
  });
  expect(streams[0].closed).toBe(true);
  expect(reported).toHaveLength(1);
  expect(screen.getByRole('alert')).toBeTruthy();
});
