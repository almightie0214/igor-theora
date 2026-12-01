import { act, render, screen, within } from '@testing-library/react';
import { expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ApiClient } from '../../data/api';
import { ApiError, ErrorStore } from '../../data/errors';
import { AreaError, ErrorToasts, engineToasts } from './Feedback';
import { Callout } from './TextSurfaces';
import { ToastProvider } from './Toast';
import { ToastStore } from './toast-store';

it('presents API errors as toast and area, clears both on exact request success, and replaces same-key notices', async () => {
  let failA = true, failOther = true;
  const api = new ApiClient(async path => {
    if (path === '/api/other') return new Response(failOther ? '별도 오류' : '{}', { status: failOther ? 500 : 200 });
    return new Response(failA ? '원인' : '{}', { status: failA ? 500 : 200 });
  });
  const toasts = new ToastStore();
  render(<ToastProvider store={toasts}><AreaError errors={api.errors} /><ErrorToasts errors={api.errors} /></ToastProvider>);
  await act(async () => { await api.get('/api/data?project=A').catch(error => api.errors.report(error)); });
  await act(async () => { await api.get('/api/other').catch(error => api.errors.report(error, 'other')); });
  expect(toasts.getSnapshot().map(item => item.title)).toEqual(['원인', '별도 오류']);
  // Same key replaces the existing toast rather than stacking a duplicate.
  act(() => api.errors.report(new ApiError('교체 오류', 'server', api.errors.begin('/api/other')), 'other'));
  expect(toasts.getSnapshot().map(item => item.title)).toEqual(['원인', '교체 오류']);
  failA = false;
  await act(async () => { await api.get('/api/data?project=B'); });
  expect(toasts.getSnapshot().map(item => item.title)).toEqual(['원인', '교체 오류']);
  await act(async () => { await api.get('/api/data?project=A'); });
  expect(toasts.getSnapshot().map(item => item.title)).toEqual(['교체 오류']);
  failOther = false;
  await act(async () => { await api.get('/api/other'); });
  expect(toasts.getSnapshot()).toHaveLength(0);
  expect(api.errors.getSnapshot().area).toBeNull();
  expect(api.errors.getSnapshot().notices).toHaveLength(0);
});

it('suppresses a duplicate AreaError when the screen already displays that failure while keeping the toast', async () => {
  const api = new ApiClient(async () => new Response('검색 서버 오류', { status: 500 }));
  const toasts = new ToastStore();
  render(<ToastProvider store={toasts}>
    <AreaError errors={api.errors} />
    <ErrorToasts errors={api.errors} />
    <main><Callout kind="error">검색 서버 오류</Callout></main>
  </ToastProvider>);
  await act(async () => { await api.get('/api/project-search?q=x').catch(error => api.errors.report(error, 'board-search')); });
  const stageAlerts = within(screen.getByRole('main')).getAllByRole('alert');
  expect(stageAlerts).toHaveLength(1);
  // Total alerts: 1 in main + 1 in toasts (no duplicate AreaError).
  expect(screen.getAllByRole('alert')).toHaveLength(2);
  expect(toasts.getSnapshot().map(item => item.title)).toEqual(['검색 서버 오류']);
});

it('keeps AreaError visible when the screen error is inert or visibility-hidden and updates via MutationObserver', async () => {
  const errors = new ErrorStore(), toasts = new ToastStore();
  const areaHost = () => document.querySelector<HTMLElement>('[data-area-error]')!;
  render(<ToastProvider store={toasts}>
    <style>{'.test-vis-hidden { visibility: hidden; }'}</style>
    <AreaError errors={errors} />
    <ErrorToasts errors={errors} />
    <div className="shell-panels" data-overlay="true">
      <div className="shell-panel-list" inert aria-hidden="true">
        <Callout kind="error">검색 서버 오류</Callout>
      </div>
    </div>
  </ToastProvider>);
  const panels = document.querySelector<HTMLElement>('.shell-panels')!;
  const list = document.querySelector<HTMLElement>('.shell-panel-list')!;
  act(() => errors.report(new ApiError('검색 서버 오류', 'server', errors.begin('/api/project-search?q=x')), 'board-search'));
  expect(areaHost().hidden).toBe(false);
  expect(within(areaHost()).getByRole('alert').textContent).toContain('검색 서버 오류');

  // Closing the overlay mutates inert/data-overlay without re-rendering AreaError -> MutationObserver hides duplicate AreaError.
  await act(async () => {
    panels.dataset.overlay = 'false';
    list.inert = false;
    list.removeAttribute('aria-hidden');
  });
  expect(areaHost().hidden).toBe(true);
  expect(within(areaHost()).queryByRole('alert')).toBeNull();

  // Re-opening the overlay sets inert -> MutationObserver restores AreaError immediately.
  await act(async () => {
    panels.dataset.overlay = 'true';
    list.inert = true;
  });
  expect(areaHost().hidden).toBe(false);
  expect(within(areaHost()).getByRole('alert').textContent).toContain('검색 서버 오류');

  // Clearing inert hides AreaError again, then hiding via CSS class visibility:hidden (without hidden/inert/inline style) restores it.
  await act(async () => { panels.dataset.overlay = 'false'; list.inert = false; });
  expect(areaHost().hidden).toBe(true);
  await act(async () => { list.classList.add('test-vis-hidden'); });
  expect(areaHost().hidden).toBe(false);
  expect(within(areaHost()).getByRole('alert').textContent).toContain('검색 서버 오류');
  await act(async () => { list.classList.remove('test-vis-hidden'); });
  expect(areaHost().hidden).toBe(true);
});

it('keeps duplicate AreaError suppressed when a shared inert ancestor like ReloadBoundary locks both AreaError and the screen', async () => {
  const errors = new ErrorStore(), toasts = new ToastStore();
  const areaHost = () => document.querySelector<HTMLElement>('[data-area-error]')!;
  render(<ToastProvider store={toasts}>
    <div className="header-reload-boundary" data-testid="reload-boundary">
      <div data-testid="shared-lock">
        <AreaError errors={errors} />
        <ErrorToasts errors={errors} />
        <div className="shell-panels" data-overlay="false">
          <div className="shell-panel-list">
            <Callout kind="error">검색 서버 오류</Callout>
          </div>
        </div>
      </div>
    </div>
  </ToastProvider>);
  const boundary = screen.getByTestId('reload-boundary');
  const sharedLock = screen.getByTestId('shared-lock');
  const list = document.querySelector<HTMLElement>('.shell-panel-list')!;

  act(() => errors.report(new ApiError('검색 서버 오류', 'server', errors.begin('/api/project-search?q=x')), 'board-search'));
  expect(areaHost().hidden).toBe(true);

  // Locking ReloadBoundary (or any shared inert ancestor of both AreaError and the screen) must NOT reveal duplicate AreaError.
  await act(async () => { boundary.inert = true; });
  expect(areaHost().hidden).toBe(true);
  await act(async () => { boundary.inert = false; sharedLock.inert = true; });
  expect(areaHost().hidden).toBe(true);

  // An inner subtree inert (PanelLayout overlay) still reveals AreaError even while a shared ancestor is inert.
  await act(async () => { list.inert = true; });
  expect(areaHost().hidden).toBe(false);
  expect(within(areaHost()).getByRole('alert').textContent).toContain('검색 서버 오류');
  await act(async () => { list.inert = false; sharedLock.inert = false; });
  expect(areaHost().hidden).toBe(true);

  // Reporting a fresh error while ReloadBoundary is already inert must keep AreaError suppressed on initial mount too.
  await act(async () => { errors.success(errors.begin('/api/project-search?q=x')); });
  expect(document.querySelector('[data-area-error]')).toBeNull();
  await act(async () => { boundary.inert = true; });
  act(() => errors.report(new ApiError('검색 서버 오류', 'server', errors.begin('/api/project-search?q=x')), 'board-search'));
  expect(areaHost().hidden).toBe(true);
});

it('keeps newer write failures against late reads and suppresses old reports after recovery or navigation', () => {
  const errors = new ErrorStore();
  render(<AreaError errors={errors} />);
  const read = errors.begin('/read'), write = errors.begin();
  act(() => errors.report(new ApiError('정지 실패', 'server', write)));
  act(() => errors.report(new ApiError('읽기 실패', 'server', read)));
  expect(screen.getByRole('alert').textContent).toContain('정지 실패');
  act(() => errors.success(errors.begin('/read')));
  expect(screen.getByRole('alert').textContent).toContain('정지 실패');
  const current = errors.begin('/read');
  act(() => errors.report(new ApiError('새 읽기 실패', 'server', current)));
  act(() => errors.success(read));
  expect(screen.getByRole('alert').textContent).toContain('새 읽기 실패');
  act(() => errors.success(errors.begin('/read')));
  act(() => errors.report(new ApiError('늦은 실패', 'server', current)));
  expect(screen.queryByRole('alert')).toBeNull();
  act(() => errors.setAddress('/next'));
  act(() => errors.report(new ApiError('이전 주소', 'server', read)));
  expect(screen.queryByRole('alert')).toBeNull();
});

it('projects engine read, restart, stop and crash changes without duplicate notices', () => {
  applyLanguage({ langCode: 'ko', languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  const store = new ToastStore();
  let previous = engineToasts(store, { state: 'running', pid: 1 });
  expect(store.getSnapshot()).toHaveLength(0);
  const restarting = { state: 'running', pid: 1, restarting: true };
  previous = engineToasts(store, restarting, previous);
  const notice = store.getSnapshot()[0];
  previous = engineToasts(store, restarting, previous);
  expect(store.getSnapshot()[0]).toBe(notice);
  expect(store.getSnapshot().map(item => item.key)).toEqual(['engine-restart']);
  previous = engineToasts(store, { state: 'running', pid: 2 }, previous);
  expect(store.getSnapshot().map(item => item.key)).toEqual(['engine-state']);
  expect(store.getSnapshot()[0].title).toContain('엔진 실행 중');
  previous = engineToasts(store, { error: '상태 실패' }, previous);
  previous = engineToasts(store, { error: '상태 실패' }, previous);
  expect(store.getSnapshot().filter(item => item.key === 'engine-read')).toHaveLength(1);
  previous = engineToasts(store, { state: 'stopped', last_exit: 9 }, previous);
  expect(store.getSnapshot().filter(item => item.key === 'engine-read')).toHaveLength(0);
  expect(store.getSnapshot().find(item => item.key === 'engine-state')?.kind).toBe('error');
  previous = engineToasts(store, { state: 'running', pid: 3, last_exit: 3 }, previous);
  expect(store.getSnapshot().find(item => item.key === 'engine-state')).toMatchObject({ kind: 'error', title: '엔진 · 엔진 오류 · exit 3' });
  const crash = store.getSnapshot().find(item => item.key === 'engine-state');
  previous = engineToasts(store, { state: 'running', pid: 3, last_exit: 3 }, previous);
  expect(store.getSnapshot().find(item => item.key === 'engine-state')).toBe(crash);
  engineToasts(store, { state: 'stopped', last_exit: 0 }, previous);
  expect(store.getSnapshot().find(item => item.key === 'engine-state')?.kind).toBe('info');
  expect(store.getSnapshot().find(item => item.key === 'engine-state')?.title).toContain('엔진 꺼짐');
  store.closeKey('engine-state');
});
