import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { head, screenFixture, task } from './screen-fixture';
import { readFixture } from './test-harness';
import { WorkspaceScreen } from './WorkspaceScreen';
import { render } from '@testing-library/react';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/goal/g?project=B'); window.innerWidth = 1440; });
const menu = async (name: string) => {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  await user.click(screen.getByRole('menuitem', { name }));
  return user;
};

it.each(['task', 'goal'] as const)('keeps accepted HTTP errors and generation locks for %s controls in the real screen', async scope => {
  const f = screenFixture(); f.mount();
  await screen.findByRole('button', { name: 'B g t' });
  const user = userEvent.setup();
  if (scope === 'goal') {
    await menu('일시정지'); await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '일시정지' }));
  } else {
    await user.click(screen.getByRole('button', { name: 'B g t' }));
    await user.click(screen.getByRole('button', { name: /B · T-1 \| B g t · 일시정지$/ }));
  }
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/execution?project=B');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toMatchObject({ project: 'B', scope, action: 'stop', expected_generation: 1 });
  await act(async () => f.writes.calls[0].reply({ project: 'B', accepted: true, generation: 3, error: 'wake failed' }, 500));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(screen.getByText('wake failed')).toBeTruthy();
  const checkLocked = async (locked: boolean) => {
    if (scope === 'goal') {
      await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
      expect(screen.getByRole('menuitem', { name: '일시정지' }).getAttribute('aria-disabled')).toBe(locked ? 'true' : null);
      await user.keyboard('{Escape}');
    } else expect(screen.getByRole('button', { name: /B · T-1/ }).hasAttribute('disabled')).toBe(locked);
  };
  await checkLocked(true);
  act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 99 } })); await checkLocked(true);
  act(() => f.store.rows({ source: 'B', execution: { available: true, generation: 2 }, tasks: [{ ...task('t', 'g', 'B'), execution: { generation: 2, selected: true } }] }));
  await checkLocked(true);
  expect(f.writes.calls).toHaveLength(1);
  act(() => f.store.rows({ source: 'B', execution: { available: true, generation: 3 }, tasks: [{ ...task('t', 'g', 'B'), execution: { generation: 3, selected: true } }] }));
  await checkLocked(false);
});

it.each([
  [409, { project: 'B', accepted: false, generation: 2, error: 'refused' }, 'refused'],
  [500, { project: 'A', accepted: true, generation: 99 }, '명령 출처가 일치하지 않습니다.'],
])('shows rejection or source mismatch without interpreting acknowledgment as state: %s', async (status, reply, error) => {
  const f = screenFixture(); f.mount(); await screen.findByRole('button', { name: 'B g t' });
  const user = await menu('일시정지');
  await user.dblClick(within(screen.getByRole('dialog')).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  await act(async () => f.writes.calls[0].reply(reply, status as number));
  expect(await screen.findByText(error as string)).toBeTruthy();
  await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  expect(screen.getByRole('menuitem', { name: '일시정지' }).getAttribute('aria-disabled')).toBeNull();
  expect(f.writes.calls).toHaveLength(1);
});

it.each([['running', true, false], ['done', true, true], ['closed', true, true], ['closed', false, false]] as const)(
  'offers revert only for an ended Goal with landed work: %s done=%s', async (status, landed, allowed) => {
  const f = screenFixture(); f.goals['B/g'] = { ...head('g', 'B'), status };
  f.tasks['B/g'] = [{ ...task('t', 'g', 'B'), status: landed ? 'done' : 'blocked', closed: !landed }];
  f.seed('B', { goals: [f.goals['B/g']], tasks: f.tasks['B/g'] });
  f.mount(); await screen.findByRole('button', { name: 'B g t' }); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  expect(!!screen.queryByRole('menuitem', { name: 'Goal 되돌리기' })).toBe(allowed);
  if (!allowed) return;
  await user.click(screen.getByRole('menuitem', { name: 'Goal 되돌리기' }));
  await user.click(screen.getByRole('button', { name: '취소' })); expect(f.writes.calls).toHaveLength(0);
  await menu('Goal 되돌리기');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Goal 되돌리기' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/goal/revert?project=B');
  expect(String(f.writes.calls[0].init.body)).toBe('goal=g');
  expect(f.writes.calls[0].init.headers).toEqual({ 'Content-Type': 'application/x-www-form-urlencoded' });
  await act(async () => f.writes.calls[0].reply({ message: 'BE-9\n' }));
  expect(await screen.findByText('되돌림 Goal BE-9 시작을 요청했습니다.')).toBeTruthy();
  await menu('Goal 되돌리기');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Goal 되돌리기' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  await act(async () => f.writes.calls[1].reply({ error: '되돌릴 변경이 없습니다' }, 400));
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', '되돌릴 변경이 없습니다');
});

it('keeps the close reason, open dialog and focus through rows, and sends nothing on cancel or losing eligibility', async () => {
  const f = screenFixture(); f.mount(); await screen.findByRole('button', { name: 'B g t' });
  const user = await menu('Goal 닫기');
  const dialog = screen.getByRole('dialog'), input = within(dialog).getByRole('textbox', { name: 'Goal 닫기 사유' }) as HTMLTextAreaElement;
  await user.type(input, 'Closing reason'); input.setSelectionRange(2, 7);
  act(() => f.store.rows({ source: 'B', goals: [{ ...head('g', 'B'), title: 'Updated Goal' }] }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(input);
  expect(input.value).toBe('Closing reason'); expect([input.selectionStart, input.selectionEnd]).toEqual([2, 7]);
  const origRaf = window.requestAnimationFrame, origCancelRaf = window.cancelAnimationFrame;
  window.requestAnimationFrame = () => 1; window.cancelAnimationFrame = () => {};
  try {
    await user.click(within(dialog).getByRole('button', { name: '취소' })); expect(f.writes.calls).toHaveLength(0);
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Goal 메뉴' }));
  } finally {
    window.requestAnimationFrame = origRaf; window.cancelAnimationFrame = origCancelRaf;
  }
  await menu('Goal 닫기'); expect(screen.getByRole('textbox', { name: 'Goal 닫기 사유' })).toHaveProperty('value', 'Closing reason');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Goal 닫기' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/goal/close?project=B');
  expect(String(f.writes.calls[0].init.body)).toBe('goal=g&reason=Closing+reason');
  await act(async () => f.writes.calls[0].reply({ error: 'stop first' }, 409));
  expect(screen.getByRole('textbox', { name: 'Goal 닫기 사유' })).toHaveProperty('value', 'Closing reason');
  act(() => f.store.rows({ source: 'B', goals: [{ ...head('g', 'B'), status: 'done' }] }));
  expect(within(screen.getByRole('dialog')).getByRole('button', { name: 'Goal 닫기' }).hasAttribute('disabled')).toBe(true);
  expect(f.writes.calls).toHaveLength(1);
});

it('keeps reserved engine Goals readable without exposing execution or destructive writes', async () => {
  const f = screenFixture(), id = 'theora-internal';
  history.replaceState({}, '', `/goal/${id}?project=B`);
  f.goals[`B/${id}`] = { ...head(id, 'B'), status: 'done', compare: true };
  f.tasks[`B/${id}`] = [{ ...task('t', id, 'B'), status: 'done', compare: true }];
  f.seed('B', { goals: [f.goals[`B/${id}`]], tasks: f.tasks[`B/${id}`] }); f.mount();
  await screen.findByRole('button', { name: `B ${id} t` });
  await userEvent.setup().click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  expect(within(screen.getByRole('menu', { name: 'Goal 메뉴' })).getAllByRole('menuitem').map(item => item.textContent)).toEqual(['Goal 카드 보기']);
  expect(f.writes.calls).toHaveLength(0);
});

it('does not assert open/zero or offer status-dependent actions while a Goal read is delayed or failed', async () => {
  const f = readFixture(); render(<f.SummaryWrapper><WorkspaceScreen /></f.SummaryWrapper>);
  await act(async () => f.requests.calls.find(call => call.path === '/api/design')!.reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [
    { id: 8, project: 'B', goal: 'g', title: 'Unknown Goal', asks: 1 },
  ] }));
  const area = screen.getByRole('region', { name: 'Goal 진행' });
  expect(within(area).getAllByText('미확인').length).toBeGreaterThan(0);
  expect(within(area).queryByText('열림')).toBeNull(); expect(within(area).queryByRole('progressbar')).toBeNull();
  const user = userEvent.setup(); await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  expect(screen.getAllByRole('menuitem').map(item => item.textContent)).toEqual(['Goal 카드 보기']);
  await user.keyboard('{Escape}');
  await act(async () => f.requests.calls.find(call => call.path === '/api/goal/g?project=B')!.reply({ error: 'offline' }, 500));
  expect(within(area).queryByText('열림')).toBeNull(); expect(within(area).queryByRole('progressbar')).toBeNull();
});

it('opens the same confirmation dialog from the direct start/pause button, posts once, and restores focus to that button on cancel', async () => {
  const f = screenFixture(); f.mount();
  await screen.findByRole('button', { name: 'B g t' });
  const user = userEvent.setup();
  const pauseBtn = screen.getByRole('button', { name: '일시정지' });
  await user.click(pauseBtn);
  const dialog = screen.getByRole('dialog', { name: '일시정지' });
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(pauseBtn);
  expect(f.writes.calls).toHaveLength(0);

  await user.click(pauseBtn);
  await user.click(within(screen.getByRole('dialog', { name: '일시정지' })).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/execution?project=B');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toMatchObject({ project: 'B', scope: 'goal', action: 'stop', expected_generation: 1 });
});
