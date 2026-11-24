import { Profiler } from 'react';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient } from '../../data/api';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { Requests } from '../../data/test-helpers';
import { ExecutionController } from './execution';
import { BulkExecutionControls, ExecutionProvider, GroupExecutionControls, TaskExecutionControls } from './ExecutionControls';
import type { ExecutionControl, Task, TaskTarget } from './types';

const language = { langCode, languages, t };
beforeEach(() => applyLanguage({ ...language, t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }));
afterEach(() => applyLanguage(language));

const control = (generation = 1): ExecutionControl => ({ available: true, generation, auto_start: false });
const task = (project = 'A', id = 't', generation = 1): Task => ({
  project, id, goal: 'g', seq: Number(id) || 1, title: id, status: 'ready',
  execution: { selected: false, active: false, generation }, execution_control: control(generation),
});
const accepted = (project: string, generation: number) => ({ project, generation, accepted: true, control: control(generation) });
const body = (requests: Requests, index: number) => JSON.parse(String(requests.calls[index].init.body));
const calls = (requests: Requests, count: number) => waitFor(() => expect(requests.calls).toHaveLength(count));
const fixture = () => {
  const requests = new Requests(), api = new ApiClient(requests.fetch);
  return { requests, owner: new ExecutionController(api), store: new ConsoleStore(api) };
};
function provide(store: ConsoleStore, children: ReactNode) {
  return <ConsoleDataProvider store={store}><ExecutionProvider>{children}</ExecutionProvider></ConsoleDataProvider>;
}
function seed(store: ConsoleStore, targets: Task[]) {
  store.base({ sources: [...new Set(targets.map(row => row.project))].map(project => ({
    project, current: project === 'A', after: 1,
    snapshot: { tasks: targets.filter(row => row.project === project), execution: control(), graph_tasks: [] },
  })) });
}

it('serializes commands and copied priority lists per source with the newest reply or observation generation', async () => {
  const { owner, requests } = fixture(), goals = ['b', 'a'];
  const start = owner.command(task(), 'start'), priority = owner.priority('A', goals, control());
  goals.reverse();
  expect((await owner.priority('A', [], control())).sent).toBe(false);
  const otherSource = owner.command(task('B'), 'stop');
  await calls(requests, 2);
  expect(body(requests, 0)).toEqual({ project: 'A', scope: 'task', action: 'start', target: 'g/t', expected_generation: 1 });
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(requests.calls[1].path).toBe('/execution?project=B');
  requests.calls[1].reply(accepted('B', 2)); await otherSource;
  owner.observe({ project: 'A', execution: control(6) });
  expect(owner.accept('A', control(4))).toBe(false);
  requests.calls[0].reply(accepted('A', 2)); await start;
  await calls(requests, 3);
  expect(requests.calls[2].path).toBe('/execution/priority?project=A');
  expect(body(requests, 2)).toEqual({ project: 'A', goals: ['b', 'a'], expected_generation: 6 });
  const stop = owner.command(task('A', 'other'), 'stop');
  requests.calls[2].reply(accepted('A', 7)); await priority;
  await calls(requests, 4);
  expect(body(requests, 3).expected_generation).toBe(7);
  requests.calls[3].reply(accepted('A', 8)); await stop;
  const clear = owner.priority('A', [], control());
  await calls(requests, 5); expect(body(requests, 4).goals).toEqual([]);
  requests.calls[4].reply(accepted('A', 9)); await clear;
});

it.each([
  ['accepted', 200, accepted('A', 2), true, null, 2],
  ['wake failed', 500, { ...accepted('A', 2), error: 'wake failed' }, true, 'wake failed', 2],
  ['refused', 409, { project: 'A', accepted: false, generation: 3, error: 'generation changed' }, false, 'generation changed', null],
  ['foreign', 200, accepted('B', 99), null, '명령 출처가 일치하지 않습니다.', null],
  ['missing source', 500, { accepted: true, error: 'read failed' }, null, 'read failed', null],
  ['missing intent', 200, { project: 'A', generation: 2 }, null, '명령 접수를 확인할 수 없습니다.', null],
  ['missing generation', 200, { project: 'A', accepted: true }, true, '명령 출처의 실행 상태를 확인할 수 없습니다.', null],
  ['missing control', 200, { project: 'A', accepted: true, generation: 2 }, true, '명령 출처의 실행 상태를 확인할 수 없습니다.', 2],
  ['empty JSON', 200, null, null, '명령 접수를 확인할 수 없습니다.', null],
] as const)('distinguishes %s without replacing rows or retrying', async (_mode, status, reply, intent, message, generation) => {
  const { owner, requests, store } = fixture(); seed(store, [task()]);
  const before = store.getSnapshot();
  const pending = owner.command(task(), 'start');
  expect((await owner.command(task(), 'start')).sent).toBe(false);
  await calls(requests, 1); requests.calls[0].reply(reply, status);
  const result = await pending;
  expect(result).toMatchObject({ sent: true, accepted: intent, generation });
  expect(result.error?.message ?? null).toBe(message);
  expect(owner.decorate(task()).execution_busy).toBe(intent === true && generation !== null);
  expect(owner.decorate(task()).execution_error).toBe(message ?? '');
  expect(store.getSnapshot()).toBe(before);
  expect(requests.calls).toHaveLength(1);
  const next = owner.command(task('A', 'next'), 'stop');
  await calls(requests, 2);
  expect(body(requests, 1).expected_generation).toBe(reply && 'project' in reply && reply.project === 'A' && 'generation' in reply ? reply.generation : 1);
  requests.calls[1].reply(accepted('A', 100)); await next;
});

it.each(['network', 'malformed', 'plain error'] as const)('treats %s as unconfirmed and releases the target', async mode => {
  let count = 0;
  const api = new ApiClient(async () => {
    count++;
    if (mode === 'network') throw new Error('network lost');
    return new Response('broken JSON', { status: mode === 'plain error' ? 500 : 200 });
  });
  const owner = new ExecutionController(api);
  for (let i = 0; i < 2; i++) {
    const result = await owner.command(task(), 'start');
    expect(result).toMatchObject({ sent: true, accepted: null, generation: null });
    expect(result.error).toBeInstanceOf(Error);
    expect(owner.decorate(task()).execution_busy).toBe(false);
  }
  expect(count).toBe(2);
});

it.each([false, true])('waits for each target row, not source-wide generation; SSE before reply=%s', async early => {
  const { owner, requests } = fixture(), original = task();
  const start = owner.command(original, 'start'); await calls(requests, 1);
  if (early) owner.observe({ project: 'A', execution: control(4) });
  expect(owner.decorate(task('A', 't', 4)).execution_busy).toBe(true);
  requests.calls[0].reply(accepted('A', 3)); await start;
  if (!early) owner.observe({ project: 'A', execution: control(4) });
  for (const [generation, waiting] of [[1, true], [3, false], [4, false], [2, true], [3, false]] as const) {
    expect(owner.decorate(task('A', 't', generation)).execution_busy).toBe(waiting);
  }
  expect(owner.decorate({ ...original, execution: undefined, execution_control: control(3) }).execution_busy).toBe(false);
  expect(owner.decorate(task('B', 't', 1)).execution_busy).toBe(false);
  expect(requests.calls).toHaveLength(1);
});

it.each([
  ['refused', { project: 'B', accepted: false, generation: 3, error: 'conflict' }, false, 'conflict'],
  ['wake', { ...accepted('B', 3), error: 'wake failed' }, true, 'wake failed'],
  ['foreign', accepted('A', 99), null, '명령 출처가 일치하지 않습니다.'],
  ['unknown', { project: 'B' }, null, '명령 접수를 확인할 수 없습니다.'],
  ['network', null, null, 'network lost'],
  ['malformed', null, null, '명령 접수를 확인할 수 없습니다.'],
  ['plain', { error: 'expected one JSON object' }, null, 'expected one JSON object'],
] as const)('reserves a fixed batch, stops at %s, counts partial acceptance and releases unsent targets', async (mode, reply, intent, reason) => {
  const requests = new Requests();
  const owner = new ExecutionController(new ApiClient(async (path, init) => {
    const response = await requests.fetch(path, init);
    if (path.endsWith('project=B') && mode === 'network') throw new Error('network lost');
    if (path.endsWith('project=B') && mode === 'malformed') return new Response('broken JSON');
    return response;
  }));
  const targets = [task('C', '1'), task('B', '2'), task('A', '2'), task('B', '1'), task('A', '1')];
  const latest = (ref: TaskTarget) => targets.find(row => row.project === ref.project && row.id === ref.id);
  const batch = owner.commandGroup(targets, 'start', latest);
  await calls(requests, 1);
  expect(body(requests, 0)).toMatchObject({ scope: 'tasks', targets: ['g/1', 'g/2'], expected_generation: 1 });
  expect((await owner.command(task('B', '1'), 'stop')).sent).toBe(false);
  const clash = await owner.commandGroup([task('C', '1')], 'stop', latest);
  expect(clash.failed?.reason).toBe('이미 진행 중인 일괄 요청이 있습니다.');
  expect(owner.decorate(task('C', '1')).execution_pending).toBe('start');
  requests.calls[0].reply(accepted('A', 2)); await calls(requests, 2);
  expect(body(requests, 1)).toMatchObject({ project: 'B', targets: ['g/1', 'g/2'] });
  requests.calls[1].reply(reply, mode === 'unknown' ? 200 : 500);
  const outcome = await batch;
  expect(outcome).toEqual({ total: 5, sent: 4, accepted: intent === true ? 4 : 2,
    refused: intent === false ? 2 : 0, unconfirmed: intent === null ? 2 : 0, unsent: 1,
    failed: { project: 'B', target: 'g/1', reason, accepted: intent } });
  expect(owner.decorate(task('B', '1')).execution_busy).toBe(intent === true);
  expect(owner.decorate(task('A', '1', 2)).execution_busy).toBe(false);
  const released = owner.command(task('C', '1', 7), 'stop');
  await calls(requests, 3); expect(body(requests, 2).expected_generation).toBe(7);
  requests.calls[2].reply(accepted('C', 8)); await released;
});

it('accepts a complete batch with one request per source and waits independently for its rows', async () => {
  const { owner, requests } = fixture(), targets = [task('A', '1'), task('A', '2'), task('B', '1')];
  const batch = owner.commandGroup(targets, 'stop', ref => targets.find(row => row.project === ref.project && row.id === ref.id));
  await calls(requests, 1); requests.calls[0].reply(accepted('A', 2));
  await calls(requests, 2); requests.calls[1].reply(accepted('B', 4));
  expect(await batch).toEqual({ total: 3, sent: 3, accepted: 3, refused: 0, unconfirmed: 0, unsent: 0, failed: null });
  expect(owner.decorate(task('A', '1', 2)).execution_busy).toBe(false);
  expect(owner.decorate(task('A', '2', 1)).execution_busy).toBe(true);
  expect(owner.decorate(task('B', '1', 3)).execution_busy).toBe(true);
  expect(owner.decorate(task('B', '1', 4)).execution_busy).toBe(false);
  expect(requests.calls).toHaveLength(2);
});

it.each(['absent', 'unavailable', 'stopping', 'pending'] as const)('preflights every batch target before sending: %s', async mode => {
  const { owner, requests } = fixture(), targets = [task('A'), task('B')];
  let pending: Promise<unknown> | undefined;
  if (mode === 'pending') { pending = owner.command(targets[1], 'start'); await calls(requests, 1); }
  const latest = (ref: TaskTarget) => {
    if (ref.project === 'A') return targets[0];
    if (mode === 'absent') return null;
    return { ...targets[1], execution: { generation: 1, stopping: mode === 'stopping' }, execution_control: { ...control(), available: mode !== 'unavailable' } };
  };
  const result = await owner.commandGroup(targets, 'start', latest);
  expect(result).toMatchObject({ sent: 0, unsent: 2, failed: { project: 'B', accepted: null } });
  expect(owner.decorate(targets[0]).execution_busy).toBe(false);
  expect(requests.calls).toHaveLength(mode === 'pending' ? 1 : 0);
  if (pending) { requests.calls[0].reply(accepted('B', 2)); await pending; }
});

it('revalidates a queued batch, releases removed members and shares generations with following single commands', async () => {
  const { owner, requests } = fixture(); let available = true;
  const latest = () => available ? task('A', '1', 7) : null;
  const first = owner.command(task('A', 'other'), 'start'); await calls(requests, 1);
  const batch = owner.commandGroup([task('A', '1')], 'stop', latest);
  available = false;
  requests.calls[0].reply(accepted('A', 2)); await first;
  expect(await batch).toMatchObject({ sent: 0, unsent: 1 });
  expect(owner.decorate(task('A', '1')).execution_busy).toBe(false);
  available = true;
  const fresh = owner.commandGroup([task('A', '1')], 'stop', latest); await calls(requests, 2);
  expect(body(requests, 1).expected_generation).toBe(7);
  const next = owner.command(task('A', 'next'), 'start');
  requests.calls[1].reply(accepted('A', 8)); await fresh; await calls(requests, 3);
  expect(body(requests, 2).expected_generation).toBe(8);
  requests.calls[2].reply(accepted('A', 9)); await next;
});

it.each([undefined, 'Registry name'])('keeps the Task control and caller name %s through acknowledgment and live SSE; stop completes only from SSE', async projectName => {
  const { store, requests } = fixture(), user = userEvent.setup(); seed(store, [{ ...task(), project_name: 'Raw name' }]);
  const { rerender } = render(provide(store, <TaskExecutionControls task={{ ...task(), project_name: projectName }} compact />));
  const trigger = screen.getByRole('button', { name: /시작$/ });
  expect(trigger.getAttribute('aria-label')).toContain(projectName ?? 'Raw name');
  const renamed = projectName === undefined ? undefined : 'Renamed registry';
  rerender(provide(store, <TaskExecutionControls task={{ ...task(), project_name: renamed }} compact />));
  expect(trigger.getAttribute('aria-label')).toContain(renamed ?? 'Raw name');
  await user.click(trigger); await calls(requests, 1);
  expect(trigger.getAttribute('aria-busy')).toBe('true');
  expect(trigger.getAttribute('aria-label')).toMatch(/시작 요청 중…$/);
  await act(async () => { requests.calls[0].reply(accepted('A', 3)); });
  expect(trigger.hasAttribute('disabled')).toBe(true);
  act(() => store.rows({ source: 'A', execution: control(3), tasks: [task('A', 't', 2)] }));
  expect(screen.getByRole('button', { name: /시작 요청 중…$/ })).toBe(trigger);
  act(() => store.rows({ source: 'B', execution: control(99), tasks: [task('B', 't', 99)] }));
  expect(trigger.getAttribute('aria-busy')).toBe('true');
  act(() => store.rows({ source: 'A', execution: control(3), tasks: [{ ...task('A', 't', 3), execution: { generation: 3, selected: true } }] }));
  expect(screen.getByRole('button', { name: /일시정지$/ })).toBe(trigger);
  expect(trigger.getAttribute('aria-label')).toContain(renamed ?? 'A');
  expect(trigger.hasAttribute('disabled')).toBe(false);
  expect(trigger.getAttribute('aria-busy')).toBeNull();
  await user.click(trigger); await calls(requests, 2);
  expect(body(requests, 1)).toMatchObject({ action: 'stop', expected_generation: 3 });
  await act(async () => { requests.calls[1].reply(accepted('A', 4)); });
  act(() => store.rows({ source: 'A', execution: control(4), tasks: [{ ...task('A', 't', 4), execution: { generation: 4, stopping: true, selected: false, active: true } }] }));
  expect(screen.getByText('일시정지 확인 대기')).toBeTruthy();
  act(() => store.rows({ source: 'A', tasks: [{ ...task('A', 't', 4), status: 'paused' }] }));
  expect(screen.getByRole('button', { name: /시작$/ }).hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(2);
});

it.each([['goal', 'start'], ['goal', 'stop'], ['project', 'start'], ['project', 'stop']] as const)(
  'confirms %s %s target and consequence, cancels without sending and sends once for the original source', async (scope, action) => {
  const { store, requests } = fixture(), user = userEvent.setup(); seed(store, [task()]);
  const target = { project: 'A', goal: 'g', execution_scope: scope, execution_control: control() };
  const { rerender } = render(provide(store, <BulkExecutionControls target={target} name="원래 대상" next={action} />));
  const trigger = screen.getByRole('button', { name: action === 'start' ? /전체 시작$/ : /전체 일시정지$/ });
  await user.click(trigger);
  expect(screen.getByRole('dialog').textContent).toContain('원래 대상');
  if (action === 'start') expect(screen.getByRole('dialog').textContent).toContain('필요한 미완료 선행 Task도 함께 시작합니다.');
  else if (scope === 'project') expect(screen.getByRole('dialog').textContent).toContain('자동시작도 꺼집니다.');
  expect(requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);
  await user.click(trigger);
  rerender(provide(store, <BulkExecutionControls target={{ ...target, project: 'B' }} name="다른 대상" next={action} />));
  expect(screen.getByRole('dialog').textContent).toContain('원래 대상');
  act(() => store.rows({ source: 'A', execution: control(7) }));
  await user.dblClick(within(screen.getByRole('dialog')).getByRole('button', { name: action === 'start' ? '시작' : '일시정지' }));
  await calls(requests, 1);
  expect(body(requests, 0)).toEqual({ project: 'A', scope, action, target: scope === 'goal' ? 'g' : '', expected_generation: 7 });
  await act(async () => { requests.calls[0].reply(accepted('A', 8)); });
  expect(requests.calls).toHaveLength(1);
});

it('requires confirmation before discarding a blocked Task and exposes a rejection next to its control', async () => {
  const { store, requests } = fixture(), user = userEvent.setup();
  const blocked = { ...task(), status: 'blocked' as const }; seed(store, [blocked]);
  render(provide(store, <TaskExecutionControls task={blocked} />));
  await user.click(screen.getByRole('button', { name: /다시 시작$/ }));
  expect(screen.getByRole('dialog').textContent).toContain('남은 질문·작업은 버립니다.');
  await user.keyboard('{Escape}');
  expect(requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: /다시 시작$/ }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '다시 시작' }));
  await calls(requests, 1); expect(body(requests, 0).action).toBe('restart');
  await act(async () => { requests.calls[0].reply({ project: 'A', accepted: false, error: 'cannot restart' }, 409); });
  expect(await screen.findByRole('status')).toHaveProperty('textContent', 'cannot restart');
  expect(screen.getByRole('button', { name: /다시 시작$/ }).hasAttribute('disabled')).toBe(false);
});

it.each(['ready', 'running', 'done', 'closed', 'removed'] as const)(
  'retains the restart confirmation and focus when SSE changes its Task to %s', async state => {
  const { store, requests } = fixture(), user = userEvent.setup();
  const blocked = { ...task(), status: 'blocked' as const }; seed(store, [blocked]);
  render(provide(store, <TaskExecutionControls task={blocked} />));
  await user.click(screen.getByRole('button', { name: /다시 시작$/ }));
  const dialog = screen.getByRole('dialog'), cancel = within(dialog).getByRole('button', { name: '취소' });
  cancel.focus(); expect(document.activeElement).toBe(cancel);
  act(() => {
    if (state === 'removed') store.rows({ source: 'A', removed: { tasks: [{ goal: 'g', id: 't' }] } });
    else store.rows({ source: 'A', tasks: [{ ...task(), status: state, closed: state === 'closed', execution: { generation: 2, active: state === 'running' } }] });
  });
  expect(screen.getByRole('dialog')).toBe(dialog);
  expect(document.activeElement).toBe(cancel);
  const confirm = within(dialog).getByRole('button', { name: '다시 시작' });
  expect(confirm.hasAttribute('disabled')).toBe(true);
  expect(within(dialog).getByRole('status').textContent).toContain(state === 'removed' ? '대상을 찾을 수 없습니다.' : '실행 제어 불가');
  await user.click(confirm); expect(requests.calls).toHaveLength(0);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);
});

it.each(['goal', 'project'] as const)('retains the %s confirmation and focus when SSE makes its source unavailable', async scope => {
  const { store, requests } = fixture(), user = userEvent.setup(); seed(store, [task()]);
  render(provide(store, <BulkExecutionControls target={{ project: 'A', goal: 'g', execution_scope: scope }} name="원래 대상" />));
  await user.click(screen.getByRole('button', { name: /전체 시작$/ }));
  const dialog = screen.getByRole('dialog'), cancel = within(dialog).getByRole('button', { name: '취소' });
  cancel.focus();
  act(() => store.rows({ source: 'A', execution: { ...control(2), available: false } }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(cancel);
  expect(dialog.textContent).toContain('원래 대상');
  expect(within(dialog).getByRole('status').textContent).toContain('실행 제어를 사용할 수 없습니다.');
  const confirm = within(dialog).getByRole('button', { name: '시작' });
  expect(confirm.hasAttribute('disabled')).toBe(true);
  await user.click(confirm); expect(requests.calls).toHaveLength(0);
  cancel.focus();
  act(() => store.rows({ source: 'A', execution: control(3) }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(cancel);
  expect(confirm.hasAttribute('disabled')).toBe(false);
  await user.click(cancel);
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);
});

it('toggles automatic start without an optimistic state change or a follow-up read', async () => {
  const { store, requests } = fixture(), user = userEvent.setup(); seed(store, [task()]);
  render(provide(store, <BulkExecutionControls target={{ project: 'A', execution_scope: 'project', execution_control: control() }} name="A" auto />));
  const toggle = screen.getByRole('button', { pressed: false });
  await user.click(toggle); await calls(requests, 1);
  expect(body(requests, 0)).toMatchObject({ scope: 'project', action: 'auto', enabled: true, expected_generation: 1 });
  await act(async () => { requests.calls[0].reply(accepted('A', 2)); });
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  expect(toggle.getAttribute('aria-busy')).toBe('true');
  const main = screen.getByRole('button', { name: /전체 시작$/ });
  expect(main.hasAttribute('disabled')).toBe(true); expect(main.getAttribute('aria-busy')).toBeNull();
  act(() => store.rows({ source: 'A', execution: { ...control(2), auto_start: true } }));
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
  expect(toggle.hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(1);
});

it.each(['pending', 'running'] as const)('confirms the %s group outcome with its fixed context and sends nothing on cancel', async status => {
  const { store, requests } = fixture(), user = userEvent.setup();
  const targets = [0, 1].map(attempt => ({ ...task('A', String(attempt + 1)), attempt,
    status: status === 'pending' ? 'ready' as const : 'running' as const,
    execution: { generation: 1, selected: true, active: status === 'running' } }));
  seed(store, targets);
  const { rerender } = render(provide(store, <GroupExecutionControls targets={targets} action="stop" status={status} />));
  const trigger = screen.getByRole('button', { name: '일시정지' });
  await user.click(trigger);
  const dialog = screen.getByRole('dialog');
  if (status === 'pending') {
    expect(dialog.textContent).toContain('선택을 풀 Task 2개');
    expect(dialog.textContent).toContain('시작한 적 없는 Task는 대기로 돌아가고, 이미 시작했던 Task는 일시정지됩니다.');
  } else expect(dialog.textContent).toContain('일시정지할 Task 2개');
  const note = dialog.textContent;
  rerender(provide(store, <GroupExecutionControls targets={targets} action="stop" status={status === 'pending' ? 'running' : 'pending'} />));
  expect(dialog.textContent).toBe(note);
  expect(requests.calls).toHaveLength(0);
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it('keeps confirmed group members fixed across rerenders and reports partial acceptance without sending the remainder', async () => {
  const { store, requests } = fixture(), user = userEvent.setup();
  const targets = [task('A', '1'), task('B', '1'), task('C', '1')]; seed(store, targets);
  const { rerender } = render(provide(store, <GroupExecutionControls targets={targets} action="start" status="running" />));
  await user.click(screen.getByRole('button', { name: '시작' }));
  const dialog = screen.getByRole('dialog'); expect(within(dialog).getAllByRole('listitem')).toHaveLength(3);
  await user.click(within(dialog).getByRole('button', { name: '취소' })); expect(requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '시작' }));
  rerender(provide(store, <GroupExecutionControls targets={[task('C', '2')]} action="stop" status="pending" />));
  expect(screen.getByRole('dialog').textContent).toContain('A · g/1');
  const confirm = within(screen.getByRole('dialog')).getByRole('button', { name: '시작' });
  await user.click(confirm); await user.click(confirm); await calls(requests, 1);
  await act(async () => { requests.calls[0].reply(accepted('A', 2)); }); await calls(requests, 2);
  await act(async () => { requests.calls[1].reply({ project: 'B', accepted: false, error: 'conflict' }, 409); });
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  const result = screen.getByRole('status').textContent;
  expect(result).toContain('거부 1'); expect(result).toContain('미전송 1'); expect(result).toContain('실제 상태는 SSE로 확인합니다');
  expect(requests.calls).toHaveLength(2);
});

it('updates only the affected TaskExecutionControls row from the per-source index without committing sibling rows or unrelated notices', async () => {
  const { store } = fixture();
  const a1 = task('A', '1'), a2 = task('A', '2'), b1 = task('B', '1');
  seed(store, [a1, a2, b1]);
  const commits = { a1: 0, a2: 0, b1: 0 };
  render(provide(store, <>
    <Profiler id="a1" onRender={() => { commits.a1++; }}><TaskExecutionControls task={a1} compact /></Profiler>
    <Profiler id="a2" onRender={() => { commits.a2++; }}><TaskExecutionControls task={a2} compact /></Profiler>
    <Profiler id="b1" onRender={() => { commits.b1++; }}><TaskExecutionControls task={b1} compact /></Profiler>
  </>));
  commits.a1 = commits.a2 = commits.b1 = 0;

  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  expect(commits).toEqual({ a1: 0, a2: 0, b1: 0 });

  act(() => store.rows({ source: 'B', tasks: [{ ...b1, execution: { selected: true, generation: 2 } }] }));
  expect(commits.a1).toBe(0);
  expect(commits.a2).toBe(0);
  expect(commits.b1).toBeGreaterThan(0);
  commits.b1 = 0;

  act(() => store.rows({ source: 'A', tasks: [{ ...a1, execution: { selected: true, generation: 2 } }] }));
  expect(commits.a1).toBeGreaterThan(0);
  expect(commits.a2).toBe(0);
  expect(commits.b1).toBe(0);
  commits.a1 = 0;

  act(() => store.rows({ source: 'A', graph_tasks: [{ ...a2, execution: { selected: true, generation: 3 } }] }));
  expect(commits.a1).toBe(0);
  expect(commits.a2).toBeGreaterThan(0);
  expect(screen.getAllByRole('button', { name: /일시정지$/ })).toHaveLength(3);
});
