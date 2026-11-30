import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { mount } from './test-helpers';

afterEach(() => window.history.replaceState({}, '', '/'));
const grid = () => screen.getByRole('grid', { name: 'Provider 계정' });
async function keyForm() {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  await user.click(screen.getByRole('button', { name: 'Claude API 키' }));
  const input = within(screen.getByRole('dialog', { name: 'Claude API 키' })).getByLabelText('API 키') as HTMLInputElement;
  await user.type(input, 'retained-secret');
  return { user, input };
}

it('keeps account sorting on settings tab and same-project round trips, and resets it only on real project selection changes', async () => {
  const f = await mount(undefined, undefined, true), user = userEvent.setup();
  const go = async (path: string) => act(async () => { window.history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
  await go('/tasks?project=A'); await screen.findByRole('heading', { name: 'Tasks' });
  await go('/settings/accounts'); await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(within(grid()).getByRole('button', { name: '사용량' }));
  const order = () => within(grid()).getByRole('columnheader', { name: /사용량/ }).getAttribute('aria-sort');
  const sorted = order(); expect(sorted).not.toBe('none');
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(order()).toBe(sorted);
  // Leaving to the same selected project (?project=A) and returning must not reset the sort.
  await go('/tasks?project=A'); await screen.findByRole('heading', { name: 'Tasks' });
  await go('/settings/accounts'); await screen.findByRole('grid', { name: 'Provider 계정' });
  expect(order()).toBe(sorted);
  const name = within(grid()).getByRole('button', { name: /Codex user/ });
  name.focus(); await user.keyboard('{Alt>}{ArrowDown}{/Alt}');
  expect(f.posts().filter(post => post.path === '/provider/order')).toHaveLength(0);
  // A real project selection change while hidden resets the shared page-lifetime TablePreferences.
  await go('/tasks?project=B'); await screen.findByRole('heading', { name: 'Tasks' });
  await go('/tasks?project=A'); await screen.findByRole('heading', { name: 'Tasks' });
  await go('/settings/accounts'); await screen.findByRole('grid', { name: 'Provider 계정' });
  expect(order()).toBe('none');
  within(grid()).getByRole('button', { name: /Codex user/ }).focus();
  await user.keyboard('{Alt>}{ArrowDown}{/Alt}');
  await waitFor(() => expect(f.posts().filter(post => post.path === '/provider/order')).toHaveLength(1));
});

it.each([200, 400])('settles a key save while the preserved settings screen is hidden (%s)', async status => {
  const held = deferred<Response>(), f = await mount(undefined, undefined, true);
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const { input, user } = await keyForm();
  f.state.post = held.promise;
  await user.keyboard('{Enter}');
  await waitFor(() => expect(f.posts().filter(post => post.path === '/provider/key')).toHaveLength(1));
  await act(async () => { window.history.pushState({}, '', '/tasks'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'Tasks' });
  await act(async () => held.resolve(Response.json(status === 200 ? {} : { error: 'key refused' }, { status })));
  await act(async () => { window.history.back(); });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  if (status === 200) expect(screen.queryByRole('dialog')).toBeNull();
  else {
    expect(within(screen.getByRole('dialog', { name: 'Claude API 키' })).getByLabelText('API 키')).toBe(input);
    expect(input.value).toBe('retained-secret'); expect(input.disabled).toBe(false);
    expect(within(screen.getByRole('dialog')).getByText('key refused')).toBeTruthy();
    f.state.post = null; await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '저장' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  }
});

it('ignores composing and repeated Enter, blocks duplicate submit and never closes a newer dialog', async () => {
  const held = deferred<Response>(), f = await mount();
  const { input, user } = await keyForm();
  f.state.post = held.promise;
  fireEvent.compositionStart(input); fireEvent.keyDown(input, { key: 'Enter' });
  fireEvent.submit(input.closest('form')!);
  fireEvent.compositionEnd(input);
  fireEvent.compositionStart(input); fireEvent.keyDown(input, { key: 'Enter' });
  fireEvent.blur(input);
  fireEvent.keyDown(input, { key: 'Enter', repeat: true });
  fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 });
  expect(f.posts()).toHaveLength(0);
  fireEvent.keyDown(input, { key: 'Enter' }); fireEvent.submit(input.closest('form')!);
  expect(f.posts()).toHaveLength(1);
  await user.keyboard('{Escape}');
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  const next = screen.getByRole('dialog', { name: '계정 추가' });
  await act(async () => held.resolve(Response.json({})));
  expect(next.isConnected).toBe(true); expect(screen.getByRole('dialog')).toBe(next);
});

it('keeps disconnect failures in the confirmation and retries without a forced settings GET', async () => {
  const f = await mount(), user = userEvent.setup(); f.state.postStatus = 500; f.state.postBody = 'disconnect refused';
  const before = f.calls.length;
  await user.click(within(screen.getByRole('row', { name: /Coral key/ })).getByRole('button', { name: '연결 해제' }));
  await user.click(screen.getByRole('button', { name: '해제' }));
  const dialog = screen.getByRole('dialog', { name: '연결 해제' });
  expect(within(dialog).getByText(/disconnect refused/)).toBeTruthy();
  f.state.postStatus = 200;
  await user.click(within(dialog).getByRole('button', { name: '해제' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(f.calls.slice(before).map(call => call.method)).toEqual(['POST', 'POST']);
});

it('keeps hidden key and workspace drafts in the language reload guard, and cancels without losing either', async () => {
  const f = await mount(undefined, undefined, true);
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const { input, user } = await keyForm();
  await user.type(within(screen.getByRole('dialog')).getByLabelText('워크스페이스 ID (선택)'), 'wrkspc_retained');
  await act(async () => { window.history.pushState({}, '', '/tasks'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'Tasks' });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const opener = within(nav).getByRole('button', { name: /엔진|상태 확인 불가/ });
  await user.click(opener);
  await waitFor(() => expect(opener.getAttribute('aria-expanded')).toBe('true'));
  // happy-dom has no hit testing, so menu rows are activated the way the keyboard does it: a synthesized click.
  const language = within(document.getElementById(opener.getAttribute('aria-controls')!)!).getByRole('menuitem', { name: /^언어/ });
  act(() => { fireEvent.click(language); });
  await waitFor(() => expect(language.getAttribute('aria-expanded')).toBe('true'));
  act(() => { fireEvent.click(within(document.getElementById(language.getAttribute('aria-controls')!)!).getByRole('menuitemradio', { name: 'English' })); });
  const confirm = await screen.findByRole('dialog', { name: '언어 변경' });
  expect(f.posts().some(post => post.path === '/settings/language')).toBe(false);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await act(async () => { window.history.back(); });
  const dialog = await screen.findByRole('dialog', { name: 'Claude API 키' });
  expect(within(dialog).getByLabelText('API 키')).toBe(input); expect(input.value).toBe('retained-secret');
  expect((within(dialog).getByLabelText('워크스페이스 ID (선택)') as HTMLInputElement).value).toBe('wrkspc_retained');
  expect(f.posts().filter(post => ['/provider/key', '/settings/language'].includes(post.path))).toHaveLength(0);
  // Cancel dismisses this form, not the independent header tools surface.
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(screen.queryByRole('dialog', { name: 'Claude API 키' })).toBeNull();
  expect(screen.queryByRole('dialog', { name: '계정 추가' })).toBeNull();
});

it('prevents leaving the screen during an active account drag until Escape cancels it', async () => {
  await mount(undefined, undefined, true);
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const scroll = document.querySelector<HTMLElement>('.table-scroll')!;
  const rowA = screen.getByRole('row', { name: /Codex user/ });
  const rowB = screen.getByRole('row', { name: /Codex second/ });
  const rect = (top: number, height = 36) => ({ left: 0, right: 400, top, bottom: top + height, width: 400, height, x: 0, y: top, toJSON: () => ({}) }) as DOMRect;
  scroll.getBoundingClientRect = () => rect(0, 200);
  rowA.getBoundingClientRect = () => rect(0, 36);
  rowB.getBoundingClientRect = () => rect(36, 36);
  const cell = rowA.querySelector<HTMLElement>('td[data-column="detail"]')!;
  const dispatchPointer = (target: EventTarget, type: string, clientY: number) => {
    const event = new PointerEvent(type, { bubbles: true, cancelable: true, button: 0, pointerId: 9, pointerType: 'mouse', clientX: 20, clientY });
    Object.defineProperty(event, 'pageX', { value: 20 });
    Object.defineProperty(event, 'pageY', { value: clientY });
    act(() => { target.dispatchEvent(event); });
  };
  dispatchPointer(cell, 'pointerdown', 10);
  dispatchPointer(window, 'pointermove', 50);
  expect(rowA.querySelector('[data-drag-source]')).toBeTruthy();

  const boardLink = screen.getByRole('link', { name: /^Task(?: ·|$)/ });
  fireEvent.click(boardLink);
  expect(window.location.pathname).toBe('/settings/accounts');
  expect(screen.queryByRole('heading', { name: 'Tasks' })).toBeNull();
  const unloadDuringDrag = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(unloadDuringDrag);
  expect(unloadDuringDrag.defaultPrevented).toBe(true);
  // History back (popstate) during an active drag restores the dragged screen's address.
  window.history.replaceState({ from: 'back' }, '', '/tasks');
  act(() => { window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(window.location.pathname).toBe('/settings/accounts');
  expect(screen.queryByRole('heading', { name: 'Tasks' })).toBeNull();

  act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
  expect(rowA.querySelector('[data-drag-source]')).toBeNull();
  dispatchPointer(window, 'pointerup', 50);

  const unloadAfterCancel = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(unloadAfterCancel);
  expect(unloadAfterCancel.defaultPrevented).toBe(false);
  fireEvent.click(boardLink);
  await screen.findByRole('heading', { name: 'Tasks' });
  expect(window.location.pathname).toBe('/tasks');
});
