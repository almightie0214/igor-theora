import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Requests } from '../../data/test-helpers';
import { AssistantApprovals, AssistantForward, AssistantIdentity, AssistantUndo, requestText } from './AssistantTurn';
import { mountTurn } from './test-helpers';
import type { AssistantAsk, AssistantRequest } from './types';

const ask: AssistantAsk = { run: 7, status: 'pending', request: { seq: 3, kind: 'run', argv: ['echo', '<img src=x>\n  two'], cwd: 'C:\\work', outside: true, reason: '외부 내용\n  확인' } };
it.each(['allow', 'deny'])('approvals keep identity across SSE and send one scoped %s request', async decision => {
  const requests = new Requests(), user = userEvent.setup();
  const f = mountTurn(<AssistantApprovals project="B & C" turn={{ id: 2, asks: [ask] }} />, requests.fetch);
  const card = screen.getByRole('region', { name: '승인 요청' }), approve = within(card).getByRole('button', { name: '승인' });
  expect(card.textContent).toContain('<img src=x>'); expect(card.querySelector('img')).toBeNull();
  approve.focus();
  f.update(<AssistantApprovals project="B & C" turn={{ id: 2, asks: [{ ...ask, request: { ...ask.request } }] }} />);
  expect(document.activeElement).toBe(approve);
  await user.click(within(card).getByRole('button', { name: decision === 'allow' ? '승인' : '거부' }));
  expect(within(card).getByRole('button', { name: '승인' }).hasAttribute('disabled')).toBe(true);
  await user.click(within(card).getByRole('button', { name: '거부' }));
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].path).toBe('/design/decide?project=B+%26+C');
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ run: 7, seq: 3, decision });
  await act(async () => requests.calls[0].reply({ decision }));
  await screen.findByText(new RegExp(decision === 'allow' ? '이번 승인' : '거부'));
  expect(screen.queryByRole('region', { name: '승인 요청' })).toBeNull(); expect(requests.calls).toHaveLength(1);
});
it.each([400, 409, 410, 500])('failed approval %s stays readable and can retry without losing its target', async status => {
  const requests = new Requests(), user = userEvent.setup();
  mountTurn(<AssistantApprovals project="B" turn={{ id: 2, asks: [ask] }} />, requests.fetch);
  await user.click(screen.getByRole('button', { name: '승인' }));
  await act(async () => requests.calls[0].reply({ error: 'decision refused' }, status));
  await screen.findByRole('alert');
  expect(screen.getByText(/decision refused/)).toBeTruthy();
  expect(screen.getByRole('button', { name: '승인' }).hasAttribute('disabled')).toBe(false);
  await user.click(screen.getByRole('button', { name: '거부' }));
  expect(requests.calls).toHaveLength(2);
  await act(async () => requests.calls[1].reply({ decision: 'deny' }));
});
it.each([
  [{ kind: 'send', tool: 'mail.send', input: '{"body":"<b>x</b>"}' }, 'mail.send\n{"body":"<b>x</b>"}'],
  [{ kind: 'write', tool: 'edit_file', path: 'C:\\draft', bytes: 0, old: '<b>old</b>\n', new: '' }, '고치기\nC:\\draft\n0 바이트\nold:\n<b>old</b>\n\nnew:\n'],
  [{ kind: 'write', tool: 'delete_file', path: '/gone', bytes: 20 }, '지우기\n/gone\n20 바이트\n'],
  [{ kind: 'write', tool: 'write_file', path: '/new', bytes: 4, preview: '<b>x</b>' }, '만들기\n/new\n4 바이트\n<b>x</b>'],
  [{ kind: 'write', tool: 'write_file', exists: true, path: '/old', bytes: 4, preview: '<b>x</b>' }, '덮어쓰기\n/old\n4 바이트\n<b>x</b>'],
] as const)('renders complete escaped action input for $0.tool', (request, expected) => {
  mountTurn(<AssistantApprovals project="A" turn={{ id: 1, asks: [{ ...ask, request: { seq: 1, ...request } as AssistantRequest }] }} />, async () => Response.json({}));
  expect(requestText({ seq: 1, ...request } as AssistantRequest)).toBe(expected);
  expect(screen.getByRole('region').querySelector('pre')?.textContent).toBe(expected);
  expect(screen.getByRole('region').querySelector('b')).toBeNull();
});
it('shows completed decisions without controls and expands untrusted source without interpreting HTML', async () => {
  const requests = new Requests(), user = userEvent.setup();
  mountTurn(<AssistantApprovals project="A" turn={{ id: 1, asks: ['allow', 'deny', 'expired'].map((status, i) => ({ ...ask, status, request: { ...ask.request, seq: i } })),
    blocked: [{ source: '<img src=x>', text: '<script>blocked()</script>\n  original' }] }} />, requests.fetch);
  expect(screen.queryByRole('button', { name: '승인' })).toBeNull();
  expect(screen.getByText(/만료 · 실행하지 않음/)).toBeTruthy();
  const summary = screen.getByText(/주입 의심 표시:/); await user.click(summary);
  expect(summary.closest('details')?.open).toBe(true);
  expect(summary.closest('details')?.querySelector('pre')?.textContent).toBe('<script>blocked()</script>\n  original');
  expect(summary.closest('details')?.querySelector('img,script')).toBeNull(); expect(requests.calls).toHaveLength(0);
});
it('undo confirms paths, cancels with focus return, retains failures and reports restored/skipped files', async () => {
  const requests = new Requests(), user = userEvent.setup();
  mountTurn(<AssistantUndo project="B" turn={{ id: 12, undo: ['/before', '/later'] }} />, requests.fetch);
  const trigger = screen.getByRole('button', { name: '되돌리기' }); await user.click(trigger);
  let dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByText('/later')).toBeTruthy(); await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull()); expect(document.activeElement).toBe(trigger);
  expect(requests.calls).toHaveLength(0);
  await user.click(trigger); dialog = within(await screen.findByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: '되돌리기' }));
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ turn: 12 });
  expect(requests.calls[0].path).toBe('/design/undo?project=B');
  await act(async () => requests.calls[0].reply({ error: 'undo refused' }, 409));
  await dialog.findByRole('alert'); await user.click(dialog.getByRole('button', { name: '되돌리기' }));
  await act(async () => requests.calls[1].reply({ restored: ['/before'], skipped: ['/later'] }));
  await screen.findByText(/되돌림: \/before/); expect(screen.queryByRole('dialog')).toBeNull();
  expect(screen.queryByRole('button', { name: '되돌리기' })).toBeNull(); expect(requests.calls).toHaveLength(2);
});
it('forwards only to other projects with one scoped request and navigates to the returned source', async () => {
  const requests = new Requests(), user = userEvent.setup();
  mountTurn(<AssistantForward project="A" chat={3} turn={9} projects={[{ id: 'A', name: 'Same' }, { id: 'B', name: 'Other' }]} />, requests.fetch);
  const trigger = screen.getByRole('button', { name: '다른 프로젝트로 보내기' }); trigger.focus(); await user.keyboard('{ArrowDown}');
  expect(screen.queryByRole('menuitem', { name: 'Same' })).toBeNull();
  await user.click(await screen.findByRole('menuitem', { name: 'Other' }));
  expect(requests.calls[0].path).toBe('/design/forward?project=A'); expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ chat: 3, turn: 9, target: 'B' });
  await act(async () => requests.calls[0].reply({ chat: 20, project: 'B' }));
  expect(window.location.pathname).toBe('/design/20'); expect(new URLSearchParams(window.location.search).get('source')).toBe('B'); expect(requests.calls).toHaveLength(1);
});
it('keeps forwarding failures inline and shows the empty-target explanation', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = mountTurn(<AssistantForward project="A" chat={3} turn={9} projects={[{ id: 'B', name: 'Other' }]} />, requests.fetch);
  await user.click(screen.getByRole('button', { name: '다른 프로젝트로 보내기' })); await user.click(await screen.findByRole('menuitem', { name: 'Other' }));
  await act(async () => requests.calls[0].reply({ error: 'forward refused' }, 500)); await screen.findByRole('alert');
  f.update(<AssistantForward project="A" chat={3} turn={9} projects={[]} />);
  await user.click(screen.getByRole('button', { name: '다른 프로젝트로 보내기' }));
  expect(await screen.findByText('등록된 다른 프로젝트가 없습니다.')).toBeTruthy();
});
it.each(['', '나래 <&'])('uses the configured profile name %s with a Theora fallback', name => {
  mountTurn(<AssistantIdentity profile={{ name, avatar: 'profile v' }} />, async () => Response.json({}));
  expect(screen.getByRole('img', { name: name || 'Theora' }).getAttribute('src')).toBe('/api/assistant/avatar?v=profile%20v');
});
