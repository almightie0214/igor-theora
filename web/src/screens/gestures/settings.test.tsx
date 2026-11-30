import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { language, mountSettings } from '../settings/test-helpers';
import section, { GestureSettings } from './settings';
import { GestureServices } from './GestureServices';
import { GesturePreferences } from './preferences';
import { ConsoleDataProvider, ConsoleStore, ApiClient } from '../../data';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { pointer, stroke } from './test-helpers';
import { deferred } from '../../data/test-helpers';

beforeEach(() => { localStorage.clear(); language(); });
const button = (name: string) => name === '마우스 제스처'
  ? screen.getAllByRole('button', { name }).find(node => node.hasAttribute('aria-pressed'))!
  : screen.getByRole('button', { name });
function mount() { return mountSettings('/settings/gestures', { sections: [section] }); }
async function choose(name: string) {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: /기능/ }));
  await user.click(screen.getByRole('option', { name }));
}
function saved() { return JSON.parse(localStorage.getItem('theora.gestures.browser')!) as { enabled: boolean; bindings: { sequence: string; action: string }[] }; }
it('opens without server settings and applies only confirmed add/edit/delete mappings; keeps focus and rejects duplicates', async () => {
  const f = mount(), user = userEvent.setup();
  expect(f.calls.some(call => call.path.startsWith('/api/settings'))).toBe(false);
  expect(button('마우스 제스처').getAttribute('aria-pressed')).toBe('true');
  await user.click(button('마우스 제스처')); expect(button('마우스 제스처').getAttribute('aria-pressed')).toBe('false');
  expect(localStorage.getItem('theora.gestures.browser')).toBe(null);
  await user.click(button('매핑 추가')); expect(document.activeElement).toBe(screen.getByRole('group', { name: '제스처 그리기' }));
  await user.click(button('확정')); expect(screen.getByRole('alert').textContent).toContain('방향 조합');
  await user.click(button('왼쪽 방향 추가')); await user.click(button('오른쪽 방향 추가')); await user.click(button('확정'));
  expect(screen.getByRole('alert').textContent).toBe('기능을 선택하세요.');
  await user.click(button('마지막 방향 지우기')); await choose('앞으로'); await user.click(button('확정'));
  expect(screen.getByRole('alert').textContent).toContain('이미 뒤로');
  await user.click(button('다시 그리기')); await user.click(button('아래쪽 방향 추가')); await user.click(button('오른쪽 방향 추가'));
  await choose('사용량');
  await waitFor(() => expect(saved()?.enabled).toBe(false)); expect(saved().bindings).toHaveLength(4);
  await user.click(button('확정')); expect(screen.queryByRole('dialog')).toBe(null); expect(document.activeElement).toBe(button('매핑 추가'));
  await waitFor(() => expect(saved().bindings.at(-1)).toEqual({ sequence: 'DR', action: 'usage' }));
  await user.click(button('매핑 편집 ↓→')); await user.click(button('다시 그리기'));
  await user.click(button('위쪽 방향 추가')); await user.click(button('왼쪽 방향 추가')); await choose('앞으로');
  fireEvent.submit(screen.getByRole('dialog').querySelector('form')!);
  await waitFor(() => expect(saved().bindings.at(-1)).toEqual({ sequence: 'UL', action: 'forward' }));
  expect(document.activeElement).toBe(button('매핑 추가'));
  await user.click(button('삭제 ↑←')); await user.click(button('취소')); expect(button('매핑 편집 ↑←')).toBeTruthy();
  await user.click(button('삭제 ↑←'));
  const origRaf = window.requestAnimationFrame, origCancelRaf = window.cancelAnimationFrame;
  window.requestAnimationFrame = () => 1; window.cancelAnimationFrame = () => {};
  try {
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '삭제' }));
    await waitFor(() => expect(saved().bindings).toHaveLength(4)); expect(document.activeElement).toBe(button('매핑 추가'));
  } finally {
    window.requestAnimationFrame = origRaf; window.cancelAnimationFrame = origCancelRaf;
  }
  for (const arrow of ['←', '→', '↑', '↓']) {
    await user.click(button('매핑 편집 ' + arrow)); await choose('사용량'); await user.click(button('확정'));
    expect(screen.queryByRole('dialog')).toBe(null);
    await user.click(button('삭제 ' + arrow)); await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '삭제' }));
  }
  await waitFor(() => expect(saved().bindings).toEqual([])); expect(screen.getByText('등록된 조합이 없습니다.')).toBeTruthy();
});
it('records while OFF, keeps the completed draft on cancelled strokes and preserves editor through SSE/resize', async () => {
  const f = mountSettings('/settings/accounts', { sections: [section] }), user = userEvent.setup(), delayed = deferred<Response>();
  f.state.read = delayed.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  await user.click(screen.getByRole('link', { name: '마우스 제스처' }));
  await user.click(button('마우스 제스처')); await user.click(button('매핑 추가'));
  const area = screen.getByRole('group', { name: '제스처 그리기' });
  stroke(area, 'DR'); expect(screen.getByLabelText('방향 조합').textContent).toBe('↓→');
  stroke(area, 'U', false); expect(screen.getByLabelText('방향 조합').textContent).toBe('↑');
  fireEvent.keyDown(area, { key: 'Escape' }); expect(screen.getByRole('dialog')).toBeTruthy();
  expect(screen.getByLabelText('방향 조합').textContent).toBe('↓→'); pointer(area, 'pointerup', { clientY: 80 });
  await choose('사용량'); const select = screen.getByRole('button', { name: /기능/ }); act(() => select.focus());
  const dialog = screen.getByRole('dialog');
  await act(async () => delayed.resolve(Response.json(f.state.data)));
  act(() => { f.store.tables({ project: 'A', tables: ['login'] }); window.dispatchEvent(new Event('resize')); });
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(select);
  expect(screen.getByLabelText('방향 조합').textContent).toBe('↓→');
  await user.keyboard('{Escape}'); expect(screen.queryByRole('dialog')).toBe(null); expect(document.activeElement).toBe(button('매핑 추가'));
  await waitFor(() => expect(saved().bindings).toHaveLength(4));
});
it('keeps OFF on failed storage, retries latest confirmed mapping and does not POST', async () => {
  const user = userEvent.setup(); let denied = true, calls = 0;
  const preferences = new GesturePreferences(false, () => ({ getItem: key => localStorage.getItem(key), setItem: (key, value) => {
    if (denied) throw new Error('denied'); localStorage.setItem(key, value);
  } }));
  render(<ConsoleDataProvider store={new ConsoleStore(new ApiClient(async () => { calls++; return Response.json({}); }))}>
    <ReloadBoundary><GestureServices preferences={preferences}><GestureSettings /></GestureServices></ReloadBoundary></ConsoleDataProvider>);
  {
    await user.click(button('마우스 제스처'));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('현재 화면에만 적용됨'));
    await user.click(button('매핑 추가')); stroke(screen.getByRole('group', { name: '제스처 그리기' }), 'DR'); await choose('사용량');
    await user.click(button('확정')); expect(button('마우스 제스처').getAttribute('aria-pressed')).toBe('false');
    denied = false; await user.click(button('다시 시도'));
    expect(saved().enabled).toBe(false); expect(saved().bindings.at(-1)).toEqual({ sequence: 'DR', action: 'usage' });
    expect(calls).toBe(0);
  }
});
it('flushes only confirmed local settings on navigation, closes recording and drops an unfinished mapping', async () => {
  mount(); const user = userEvent.setup();
  await user.click(button('마우스 제스처')); await user.click(button('매핑 추가'));
  const area = screen.getByRole('group', { name: '제스처 그리기' }); stroke(area, 'DR', false);
  await act(async () => { history.pushState({}, '', '/tasks'); window.dispatchEvent(new Event('theora:navigate')); });
  expect(screen.queryByRole('dialog')).toBe(null); expect(saved().enabled).toBe(false); expect(saved().bindings).toHaveLength(4);
  pointer(area, 'pointerup', { clientX: 120, clientY: 120 });
  await act(async () => { history.pushState({}, '', '/settings/gestures'); window.dispatchEvent(new Event('theora:navigate')); });
  expect(screen.queryByRole('dialog')).toBe(null); expect(saved().bindings).toHaveLength(4);
});
it('reports corrupt local storage without overwriting merely on visiting', () => {
  localStorage.setItem('theora.gestures.browser', '{'); mount();
  expect(screen.getByRole('alert').textContent).toContain('기본값'); expect(localStorage.getItem('theora.gestures.browser')).toBe('{');
});

it('binds Task · 보드 and Task · 이력 by their updated names and navigates to /tasks and /done', async () => {
  mount();
  const user = userEvent.setup();

  await user.click(button('매핑 추가'));
  await user.click(button('아래쪽 방향 추가')); await user.click(button('오른쪽 방향 추가'));
  await choose('Task · 보드');
  await user.click(button('확정'));
  expect(screen.getByText('Task · 보드')).toBeTruthy();

  await user.click(button('매핑 추가'));
  await user.click(button('위쪽 방향 추가')); await user.click(button('오른쪽 방향 추가'));
  await choose('Task · 이력');
  await user.click(button('확정'));
  expect(screen.getByText('Task · 이력')).toBeTruthy();

  await act(async () => stroke(screen.getByRole('heading', { name: '조합' }), 'DR'));
  expect(location.pathname).toBe('/tasks');

  await act(async () => stroke(screen.getByRole('heading', { name: 'Tasks' }), 'UR'));
  expect(location.pathname).toBe('/done');
});
