import { useEffect } from 'react';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleStore, ConsoleDataProvider } from '../data';
import { deferred } from '../data/test-helpers';
import { Button } from '../parts/controls';
import { ReloadBoundary, useReload } from './ReloadBoundary';
import type { ReloadWork } from './ReloadBoundary';

function Commands({ work }: { work: ReloadWork }) {
  const { leave, register } = useReload(); useEffect(() => register(work), [register, work]);
  return <><Button onPress={() => { void leave(); }}>Reload fixture</Button><textarea aria-label="draft" /></>;
}
function mount(work: ReloadWork, reload: () => void, store = new ConsoleStore(new ApiClient(async () => new Response('{}')))) {
  const result = render(<ConsoleDataProvider store={store}>
    <ReloadBoundary reload={reload}><Commands work={work} /></ReloadBoundary>
  </ConsoleDataProvider>);
  return { ...result, store };
}
it.each(['theora:navigate', 'popstate', 'visibilitychange'])('waits for pending work and cancels stale completion on %s', async event => {
  const user = userEvent.setup(), idle = deferred<void>(); let reloads = 0;
  mount({ settle: () => idle.promise, dirty: () => false }, () => { reloads++; });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(reloads).toBe(0);
  act(() => {
    if (event === 'visibilitychange') { Object.defineProperty(document, 'hidden', { configurable: true, value: true }); document.dispatchEvent(new Event(event)); }
    else window.dispatchEvent(new Event(event));
  });
  await act(async () => idle.resolve()); expect(reloads).toBe(0);
  if (event === 'visibilitychange') Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); await waitFor(() => expect(reloads).toBe(1));
});
it('does not treat settled but dirty work as saved and retains value, selection and focus on cancel', async () => {
  const user = userEvent.setup(), idle = deferred<void>(); let reloads = 0;
  mount({ settle: () => idle.promise, dirty: () => true }, () => { reloads++; });
  const field = screen.getByRole('textbox') as HTMLTextAreaElement;
  await user.type(field, 'retained draft'); field.setSelectionRange(2, 5, 'backward');
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(screen.queryByRole('dialog')).toBeNull();
  await act(async () => idle.resolve()); await user.click(screen.getByRole('button', { name: '취소' }));
  expect(field.value).toBe('retained draft'); expect([field.selectionStart, field.selectionEnd]).toEqual([2, 5]);
  expect(reloads).toBe(0); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Reload fixture' }));
});
it('shows settlement failures without losing drafts and permits retry', async () => {
  const user = userEvent.setup(); let broken = true, reloads = 0;
  mount({ settle: async () => { if (broken) throw new Error('storage failed'); }, dirty: () => false }, () => { reloads++; });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(screen.getByRole('alert').textContent).toContain('storage failed'); expect(reloads).toBe(0);
  broken = false; await user.click(screen.getByRole('button', { name: 'Reload fixture' })); await waitFor(() => expect(reloads).toBe(1));
});

function pushBase(store: ConsoleStore, engine: Record<string, unknown>) {
  act(() => {
    store.base({ sources: [{ project: 'p1', current: true, after: 1, snapshot: { engine } }] });
  });
}

it('shows UI restart notice until next base and ignores revision-only server restarts without reload', async () => {
  let reloads = 0;
  const { store } = mount({ settle: async () => {}, dirty: () => false }, () => { reloads++; });
  pushBase(store, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  expect(reloads).toBe(0);
  act(() => store.uiRestart());
  expect(screen.getByRole('status').textContent).toContain('UI 재시작 중');
  act(() => store.rows({ source: 'p1', engine: { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' } }));
  expect(screen.getByRole('status').textContent).toContain('UI 재시작 중');
  pushBase(store, { ui_revision: 'rev-2', ui_page: 'page-1', ui_style: 'style-1' });
  expect(screen.queryByRole('status')).toBeNull();
  expect(reloads).toBe(0);
  act(() => store.uiRestart());
  expect(screen.getByRole('status').textContent).toContain('UI 재시작 중');
  pushBase(store, { ui_revision: 'rev-2', ui_page: 'page-1', ui_style: 'style-1' });
  expect(screen.queryByRole('status')).toBeNull();
  expect(reloads).toBe(0);
});

it('reloads once on ui_page change and protects unsaved edits through ReloadBoundary', async () => {
  const user = userEvent.setup(); let reloads = 0;
  const { store, unmount } = mount({ settle: async () => {}, dirty: () => false }, () => { reloads++; });
  pushBase(store, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  pushBase(store, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-2' });
  pushBase(store, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-2' });
  await waitFor(() => expect(reloads).toBe(1));
  unmount();

  reloads = 0;
  const dirtyStore = new ConsoleStore(new ApiClient(async () => new Response('{}')));
  mount({ settle: async () => {}, dirty: () => false }, () => { reloads++; }, dirtyStore);
  pushBase(dirtyStore, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  const field = screen.getByRole('textbox') as HTMLTextAreaElement;
  await user.type(field, 'unsaved note'); field.setSelectionRange(1, 4);
  pushBase(dirtyStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect(field.value).toBe('unsaved note');
  expect([field.selectionStart, field.selectionEnd]).toEqual([1, 4]);
  expect(reloads).toBe(0);
  // Repeating the same ui_page does not re-open the confirmation dialog.
  pushBase(dirtyStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  expect(screen.queryByRole('dialog')).toBeNull();
  // A newer ui_page prompts again and reloads on confirmation.
  pushBase(dirtyStore, { ui_revision: 'rev-3', ui_page: 'page-3', ui_style: 'style-1' });
  await screen.findByRole('dialog', { name: '새로고침' });
  await user.click(screen.getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(reloads).toBe(1));
});

it('replaces stylesheets on ui_style-only change and retries after a stylesheet load failure', async () => {
  let reloads = 0;
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.setAttribute('href', '/assets/index-test.css');
  document.head.append(link);
  try {
    const { store } = mount({ settle: async () => {}, dirty: () => false }, () => { reloads++; });
    pushBase(store, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
    pushBase(store, { ui_revision: 'rev-2', ui_page: 'page-1', ui_style: 'style-2' });
    expect(reloads).toBe(0);
    const links = [...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')];
    expect(links.map(node => node.getAttribute('href'))).toEqual(['/assets/index-test.css', '/assets/index-test.css?v=style-2']);
    act(() => { links[1].dispatchEvent(new Event('load')); });
    await waitFor(() => expect([...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')].map(node => node.getAttribute('href')))
      .toEqual(['/assets/index-test.css?v=style-2']));
    pushBase(store, { ui_revision: 'rev-3', ui_page: 'page-1', ui_style: 'style-3' });
    const failed = [...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')];
    expect(failed).toHaveLength(2);
    act(() => { failed[1].dispatchEvent(new Event('error')); });
    await waitFor(() => expect([...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')].map(node => node.getAttribute('href')))
      .toEqual(['/assets/index-test.css?v=style-2']));
    // Failed style swap keeps the update pending and retries on the next base with the same ui_style.
    pushBase(store, { ui_revision: 'rev-3', ui_page: 'page-1', ui_style: 'style-3' });
    const retried = [...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')];
    expect(retried.map(node => node.getAttribute('href'))).toEqual(['/assets/index-test.css?v=style-2', '/assets/index-test.css?v=style-3']);
    act(() => { retried[1].dispatchEvent(new Event('load')); });
    await waitFor(() => expect([...document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')].map(node => node.getAttribute('href')))
      .toEqual(['/assets/index-test.css?v=style-3']));
    expect(reloads).toBe(0);
  } finally {
    document.head.querySelectorAll('link[rel="stylesheet"][href^="/assets/index-test.css"]').forEach(node => node.remove());
  }
});

it('resumes pending automatic ui_page reload after visibility hide, popstate abort, or settlement failure', async () => {
  // 1. Visibility hide during settlement aborts without consuming the ui_page obligation; returning reloads even with same ui_page.
  let reloads = 0;
  let flush = deferred<void>();
  const hiddenStore = new ConsoleStore(new ApiClient(async () => new Response('{}')));
  const first = mount({ settle: () => flush.promise, dirty: () => false }, () => { reloads++; }, hiddenStore);
  pushBase(hiddenStore, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  pushBase(hiddenStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  act(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await act(async () => flush.resolve());
  expect(reloads).toBe(0);
  flush = deferred<void>();
  act(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  pushBase(hiddenStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  await act(async () => flush.resolve());
  await waitFor(() => expect(reloads).toBe(1));
  first.unmount();

  // 2. popstate during settlement aborts and automatically retries after navigation settles.
  reloads = 0;
  flush = deferred<void>();
  const navStore = new ConsoleStore(new ApiClient(async () => new Response('{}')));
  const second = mount({ settle: () => flush.promise, dirty: () => false }, () => { reloads++; }, navStore);
  pushBase(navStore, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  pushBase(navStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  act(() => { window.dispatchEvent(new Event('popstate')); });
  const prevFlush = flush;
  flush = deferred<void>();
  await act(async () => prevFlush.resolve());
  expect(reloads).toBe(0);
  await act(async () => flush.resolve());
  await waitFor(() => expect(reloads).toBe(1));
  second.unmount();

  // 3. Settlement failure reports error once without looping, and retries on the next base with the same ui_page.
  reloads = 0;
  let broken = true, settleCalls = 0;
  const failStore = new ConsoleStore(new ApiClient(async () => new Response('{}')));
  mount({ settle: async () => { settleCalls++; if (broken) throw new Error('flush failed'); }, dirty: () => false }, () => { reloads++; }, failStore);
  pushBase(failStore, { ui_revision: 'rev-1', ui_page: 'page-1', ui_style: 'style-1' });
  pushBase(failStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  await screen.findByRole('alert');
  expect(reloads).toBe(0);
  expect(settleCalls).toBe(1);
  broken = false;
  pushBase(failStore, { ui_revision: 'rev-2', ui_page: 'page-2', ui_style: 'style-1' });
  await waitFor(() => expect(reloads).toBe(1));
  expect(settleCalls).toBe(2);
});
