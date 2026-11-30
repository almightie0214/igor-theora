import { act, screen, waitFor, within } from '@testing-library/react';
import { expect, it } from 'vitest';
import { body, fixture } from './test-harness';
import type { Notice } from './model';

const question: Notice = { kind: 'human_question', key: 'q42', chat: 7, task: 't', goal: 'g', seq: 1,
  title: 'Goal <title>', text: 'Choose <account>', instruction: 'Select one', reason: 'Permission' };
const dismisses = () => screen.queryAllByRole('button', { name: /^알림 지우기/ });
/** 셸 머리 줄 heading 자리. 받은편지함 본문에는 제목이 없다. */
function headerHeading() {
  const header = document.body.appendChild(document.createElement('header'));
  header.className = 'shell-header';
  header.innerHTML = '<span role="heading" aria-level="1">받은편지함</span>';
  return header.firstElementChild;
}
it('keeps source/question identity, literal titles, keyboard links and focus through SSE without answering', async () => {
  const f = fixture([question], [question, { ...question, key: 'q43', task: 'retry', seq: 2 }]);
  const second = await screen.findByRole('link', { name: 'Beta 질문 T-2 · Goal <title>' });
  second.focus();
  f.update('B', { tasks: [{ id: 'retry', goal: 'g', seq: 2, title: 'New task', round: 2 }] });
  expect(document.activeElement).toBe(second);
  expect(second.getAttribute('href')).toBe('/design/7?source=B');
  expect(screen.queryByText('Permission')).toBeNull(); expect(f.container.querySelector('textarea')).toBeNull();
  expect(f.container.querySelector('account')).toBeNull();
  await f.user.keyboard('{Enter}');
  expect(f.requests.calls.filter(call => call.init.method === 'POST')).toHaveLength(0);
  const dismiss = screen.getByRole('button', { name: '알림 지우기 · Beta · T-1 · Goal <title>' });
  await f.user.click(dismiss);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '알림 지우기 · Beta · T-2 · Goal <title>' }));
  expect(screen.queryByRole('link', { name: 'Beta 질문 T-1 · Goal <title>' })).toBeNull();
  expect(screen.getByRole('link', { name: 'Alpha 질문 T-1 · Goal <title>' })).toBeTruthy();
  expect(body(f.call('/inbox/dismiss?project=B'))).toEqual({ keys: ['q42'] });
});
it('hides immediately with independent requests, preserves SSE focus, rolls back only failed sources and retires reflected keys', async () => {
  const notices: Notice[] = [{ key: 'same', kind: 'blocked', title: 'First' }, { key: 'next', kind: 'push_failed', title: 'Next' }];
  const f = fixture(notices, notices); await waitFor(() => expect(dismisses()).toHaveLength(4));
  const heading = headerHeading();
  expect(within(f.container).queryByRole('heading')).toBeNull(); expect(screen.getByText(/^알림 4개/)).toBeTruthy();
  await f.user.click(dismisses()[0]);
  const next = dismisses()[0]; expect(document.activeElement).toBe(next);
  f.rows('A', [...notices]); expect(document.activeElement).toBe(next); expect(dismisses()).toHaveLength(3);
  await f.user.click(next); expect(dismisses()).toHaveLength(2);
  expect(f.requests.calls.filter(call => call.init.method === 'POST')).toHaveLength(2);
  await act(async () => f.requests.calls[0].reply({}));
  await act(async () => f.requests.calls[1].reply({ error: 'dismiss unavailable' }, 500));
  expect(dismisses()).toHaveLength(3); expect(screen.getByRole('alert').textContent).toContain('dismiss unavailable');
  await f.user.click(screen.getByRole('button', { name: '모두 읽음' }));
  expect(dismisses()).toHaveLength(0); expect(document.activeElement).toBe(heading);
  const all = f.requests.calls.slice(2);
  expect(all.map(call => [call.path, body(call)])).toEqual([
    ['/inbox/dismiss?project=A', { keys: ['next'] }], ['/inbox/dismiss?project=B', { keys: ['same', 'next'] }],
  ]);
  await act(async () => { all[0].reply({}); all[1].reply({ error: 'Beta failed' }, 500); });
  expect(dismisses()).toHaveLength(2); expect(screen.getByRole('alert').textContent).toContain('Beta failed');
  f.rows('A', []); f.rows('A', notices);
  expect(dismisses()).toHaveLength(4);
  heading?.parentElement?.remove();
});
it('opens failure notices at the exact source/run log, and unlinked human questions expose full literal instructions', async () => {
  const f = fixture([{ kind: 'failure_choice', key: 'cycle', task: 't', goal: 'g', seq: 1, task_title: 'Task', run: 42,
    text: 'empty_candidate — 다음 모델로 다시 시도한다\nsecond\nthird omitted' }, { ...question, chat: undefined }]);
  const cycle = await screen.findByRole('link', { name: /실패 처리/ });
  expect(cycle.getAttribute('href')).toBe('/task/g/t?source=A&run=42');
  expect(screen.queryByText(/third omitted/)).toBeNull();
  const unlinked = screen.getByRole('link', { name: /Alpha 질문/ });
  expect(unlinked.getAttribute('href')).toBe('/task/g/t?source=A');
  expect(f.container.textContent).toContain('Choose <account>\nSelect one\nPermission');
  expect(f.container.querySelector('account')).toBeNull();
  expect(f.requests.calls.filter(call => call.init.method === 'POST')).toHaveLength(0);
});
it.each(['https://example.invalid/?q=" onclick="bad', 'http://example.invalid/', 'javascript:alert(1)', 'data:text/html,bad'])('filters unsafe notice URL %s and escapes user content', async url => {
  const hostile = '<img src=x onerror="bad">';
  const f = fixture([{ key: 'url', kind: 'push_failed', title: hostile, text: hostile, url }]);
  await screen.findByText(hostile, { selector: 'strong' });
  const link = f.container.querySelector<HTMLAnchorElement>('.inbox-summary[href]');
  expect(!!link).toBe(/^https?:/.test(url)); expect(f.container.querySelector('img')).toBeNull();
  if (link) { expect(link.getAttribute('rel')).toBe('noopener noreferrer'); expect(link.getAttribute('href')).toBe(url); }
});
it.each(['revise', 'write'])('posts draft %s and registration once with source identity, keeps failures retryable and waits for SSE', async ask => {
  const label = ask === 'revise' ? '수정' : '작성';
  const f = fixture([], [{ key: 'ask', kind: 'design_ask', chat: 4, source_turn_id: 9, ask, title: 'Draft' },
    { key: 'ready', kind: 'design_ready', chat: 4, draft: 'D-1', revision: 3, title: 'Ready' }]);
  await f.user.click(await screen.findByRole('button', { name: label }));
  const call = f.call('/design/choice/answer?project=B');
  expect(body(call)).toEqual({ chat: 4, source_turn_id: 9, request_id: expect.any(String), accepts_choices: true, answers: [{ option_id: 'go' }] });
  await f.user.click(screen.getByRole('button', { name: label })); expect(f.requests.calls).toHaveLength(1);
  await act(async () => call.reply({ error: 'stale card' }, 409));
  expect(screen.getByRole('alert').textContent).toContain('stale card');
  await f.user.click(screen.getByRole('button', { name: '등록' }));
  const register = f.call('/design/register?project=B'); expect(body(register)).toEqual({ chat: 4, draft: 'D-1', revision: 3 });
  await act(async () => register.reply({ goal: 'new' }));
  expect(screen.getByText('Goal new를 등록했습니다.')).toBeTruthy(); expect(dismisses()).toHaveLength(2);
  f.rows('B', []); expect(dismisses()).toHaveLength(0);
});
it('renders design_stalled as a design chat link with no immediate action button and dismisses without design writes', async () => {
  const stalled: Notice = {
    key: 'design-stalled:4/11', kind: 'design_stalled', id: '4/11', chat: 4, revision: 2,
    title: 'Stalled chat', text: '대화 Stalled chat의 설계 검토 r2에서 blocking 지적이 줄지 않아(2 → 2) 자동 수정을 멈췄습니다.',
  };
  const f = fixture([], [stalled]);
  const link = await screen.findByRole('link', { name: /Beta 검토 멈춤 Stalled chat/ });
  expect(link.getAttribute('href')).toBe('/design/4?source=B');
  expect(screen.queryByRole('button', { name: '등록' })).toBeNull();
  expect(screen.queryByRole('button', { name: '작성' })).toBeNull();
  expect(screen.queryByRole('button', { name: '수정' })).toBeNull();
  await f.user.click(screen.getByRole('button', { name: '알림 지우기 · Beta · Stalled chat' }));
  expect(body(f.call('/inbox/dismiss?project=B'))).toEqual({ keys: ['design-stalled:4/11'] });
  expect(f.requests.calls.filter(call => call.path.startsWith('/design/'))).toHaveLength(0);
});
it('retains setup across failed home observations, never dismisses it, and wakes without refresh or installing', async () => {
  const f = fixture([{ key: 'auth', kind: 'auth_paused', title: 'Login' }]);
  await screen.findByRole('link', { name: /계정 Login/ });
  expect(screen.getByText(/^알림 1개/)).toBeTruthy();
  f.update('A', { engine: { setup_needed: ['implementer', 'reviewer'], projects: [{ name: '<project>', hosting_reason: 'gh_login' }, { name: 'Not missing', hosting_reason: 'no_upstream' }] }, providers: [] });
  const setup = screen.getByRole('region', { name: '처음 설정' });
  expect(screen.getByText(/^알림 2개/)).toBeTruthy();
  expect(within(setup).getByRole('link', { name: '프로바이더 계정 추가' }).getAttribute('href')).toBe('/settings/accounts');
  expect(within(setup).getByRole('link', { name: '역할별 모델 고르기 (구현자 · 검토자)' }).getAttribute('href')).toBe('/settings/roles');
  expect(setup.textContent).toContain('<project>'); expect(setup.textContent).not.toContain('Not missing'); expect(setup.querySelector('project')).toBeNull();
  await f.user.click(screen.getByRole('button', { name: '모두 읽음' })); expect(setup.isConnected).toBe(true);
  expect(screen.getByText(/^알림 1개/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: '모두 읽음' })).toBeNull();
  expect(screen.queryByText('볼 것이 없습니다')).toBeNull();
  await f.user.click(within(setup).getByRole('button', { name: '다시 확인' }));
  expect(body(f.call('/engine/wake'))).toEqual({});
  await act(async () => f.call('/engine/wake').reply({}));
  expect(within(setup).getByRole('button', { name: '다시 확인' })).toBeTruthy();
  f.update('A', { engine: { error: 'unreadable' } }); expect(screen.getByRole('region', { name: '처음 설정' })).toBeTruthy();
  f.update('B', { engine: { setup_needed: [] } }); expect(screen.getByRole('region', { name: '처음 설정' })).toBeTruthy();
  f.update('A', { engine: { setup_needed: [] }, providers: [{ connected: true }] });
  expect(screen.queryByRole('region', { name: '처음 설정' })).toBeNull();
  expect(screen.queryByText(/^알림 \d+개/)).toBeNull();
  expect(screen.getByText('볼 것이 없습니다')).toBeTruthy();
  f.update('A', { engine: { setup_needed: ['reviewer'] } });
  expect(screen.getByText(/^알림 1개/)).toBeTruthy();
  expect(screen.queryByText('볼 것이 없습니다')).toBeNull();
  f.update('A', { engine: { setup_needed: [] } });
  expect(screen.queryByText(/^알림 \d+개/)).toBeNull();
});
it('uses fresh readable-source setup only until a home observation has been seen', async () => {
  const f = fixture([], [], { engine: { error: 'not yet readable' } });
  await waitFor(() => expect(f.projects).toHaveLength(2));
  f.update('B', { engine: { setup_needed: ['reviewer'] } });
  expect(await screen.findByRole('region', { name: '처음 설정' })).toBeTruthy();
  f.update('B', { engine: { setup_needed: [] } }); expect(screen.queryByRole('region', { name: '처음 설정' })).toBeNull();
  f.update('A', { engine: { setup_needed: [] } }); f.update('B', { engine: { setup_needed: ['reviewer'] } });
  f.update('A', { engine: { error: 'unreadable again' } });
  expect(screen.queryByRole('region', { name: '처음 설정' })).toBeNull();
});
it('excludes unreadable sources and lets static notices expand with keyboard without changing Task state', async () => {
  const text = '이유: exit\n마지막 exit code: 1\nrestarts: 3\n멈춘 시각: 2026-11-19T17:00:00Z\n콘솔에서 다시 시작';
  const notice: Notice = { kind: 'engine_stopped', key: 'stopped', title: '🛑 Stopped <engine>', text };
  const f = fixture([notice], [question]);
  const fullBody = () => screen.queryByText(text, { normalizer: value => value });
  await screen.findByRole('link', { name: /Beta 질문/ });
  const stopped = screen.getByRole('button', { name: /Alpha 엔진 정지 Stopped <engine>/ });
  expect(fullBody()).toBeNull();
  stopped.focus(); await f.user.keyboard('{Enter}'); expect(stopped.getAttribute('aria-expanded')).toBe('true');
  expect(fullBody()?.textContent).toBe(text);
  f.rows('A', [{ ...notice, at: '2026-11-19T17:00:00Z' }]);
  expect(stopped.getAttribute('aria-expanded')).toBe('true'); expect(document.activeElement).toBe(stopped);
  expect(fullBody()?.textContent).toBe(text);
  Object.assign(f.projects[1], { error: 'database unreadable' });
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(screen.queryByRole('link', { name: /Beta 질문/ })).toBeNull());
  expect(fullBody()?.textContent).toBe(text);
  await f.user.keyboard(' '); expect(stopped.getAttribute('aria-expanded')).toBe('false');
  expect(fullBody()).toBeNull();
  expect(f.requests.calls).toHaveLength(0);
});
