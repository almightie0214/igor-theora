import { act, screen, waitFor, within } from '@testing-library/react';
import { expect, it } from 'vitest';
import { body, fixture, openRetro, retro, settings } from './test-harness';

const start = () => screen.getByRole('button', { name: '설계 시작' });
async function choose(f: ReturnType<typeof fixture>, name: string) {
  await f.user.click(screen.getByRole('button', { name: /모델$/ }));
  await f.user.click(await screen.findByRole('option', { name }));
}
async function replyCard(f: ReturnType<typeof fixture>, status = 200, source = 'Beta latest original') {
  await waitFor(() => expect(f.call('/api/retro-card/same-card?project=B')).toBeTruthy());
  await act(async () => f.call('/api/retro-card/same-card?project=B').reply(status === 200 ? { source } : { error: 'card unavailable' }, status));
}
it('defers card reads and sending until confirmation, sends only selected model fields and the latest clicked-source original', async () => {
  const f = fixture([retro], [retro]);
  await openRetro(f, settings);
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/settings']);
  expect(screen.getByRole('button', { name: /모델$/ }).textContent).toContain('codex / A');
  await choose(f, 'claude / C');
  const slider = screen.getByRole('slider', { name: '추론 강도' });
  slider.focus(); await f.user.keyboard('{Home}');
  await f.user.click(start());
  expect(start().hasAttribute('disabled')).toBe(true);
  await f.user.keyboard('{Escape}'); expect(screen.getByRole('dialog')).toBeTruthy();
  await f.user.click(start()); expect(f.requests.calls.filter(call => call.path.includes('retro-card'))).toHaveLength(1);
  await replyCard(f);
  const send = f.call('/design/send?project=B');
  expect(body(send)).toEqual({ chat: 0, text: 'retro 카드 same-card를 상담하자',
    attachments: [{ name: 'same-card.md', mime: 'text/plain', data: 'Beta latest original' }], model: { provider: 'claude', model: 'C', effort: 'low' } });
  expect(f.call('/api/retro-card/same-card?project=A')).toBeUndefined();
  await f.user.keyboard('{Escape}'); expect(screen.getByRole('dialog')).toBeTruthy();
  await act(async () => send.reply({ chat: 19 }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(window.location.pathname + window.location.search).toBe('/design/19?source=B&project=');
});
it.each(['reviewer', 'design_model'])('preserves the initial %s effort/tier outside the shown list without context_tokens', async origin => {
  const f = fixture([], [retro]);
  const input = origin === 'reviewer' ? settings : { ...settings, design_model: { provider: 'claude', model: 'C', effort: 'low', context_tokens: 456 } };
  await openRetro(f, input); await f.user.click(start()); await replyCard(f);
  expect(body(f.call('/design/send?project=B')).model).toEqual(origin === 'reviewer'
    ? { provider: 'codex', model: 'A', effort: 'xhigh', service_tier: 'priority' } : { provider: 'claude', model: 'C', effort: 'low' });
});
it.each(['취소', 'Escape'])('cancels via %s without reading a card or sending and returns focus to its row', async method => {
  const f = fixture([], [retro]);
  const trigger = await screen.findByRole('button', { name: /Beta 자가개선/ });
  await openRetro(f, settings);
  if (method === 'Escape') await f.user.keyboard('{Escape}'); else await f.user.click(screen.getByRole('button', { name: method }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/settings']);
});
it.each([404, 500])('keeps a failed card read (%s) retryable and reads its latest original again', async status => {
  const f = fixture([], [retro]); await openRetro(f, settings);
  await f.user.click(start()); await replyCard(f, status);
  expect(screen.getByRole('alert').textContent).toContain('card unavailable');
  expect(f.call('/design/send?project=B')).toBeUndefined();
  await f.user.click(start());
  const cards = f.requests.calls.filter(call => call.path.includes('retro-card'));
  expect(cards).toHaveLength(2);
  await act(async () => cards[1].reply({ source: 'Retry original' }));
  expect(body(f.call('/design/send?project=B')).attachments[0].data).toBe('Retry original');
});
it('retains selections after send rejection and keeps the same dialog/choice through rows and tables updates', async () => {
  const f = fixture([], [retro]), dialog = await openRetro(f, settings);
  await choose(f, 'claude / B'); expect(dialog.textContent).toContain('지원 목록에 없음');
  await f.user.click(start()); await replyCard(f);
  await act(async () => f.call('/design/send?project=B').reply({ error: 'chosen model rejected' }, 400));
  expect(screen.getByRole('alert').textContent).toContain('chosen model rejected');
  const select = screen.getByRole('button', { name: /모델$/ }); select.focus();
  f.rows('B', [{ ...retro, title: 'Updated' }]); act(() => f.store.tables({ project: 'B', tables: ['tasks', 'design_turns'] }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(select);
  expect(select.textContent).toContain('claude / B'); expect(start().hasAttribute('disabled')).toBe(false);
  await f.user.click(start());
  const cards = f.requests.calls.filter(call => call.path.includes('retro-card'));
  await act(async () => cards[1].reply({ source: 'retry' }));
  const sends = f.requests.calls.filter(call => call.path.includes('/design/send'));
  expect(sends).toHaveLength(2); expect(body(sends[1]).model).toEqual({ provider: 'claude', model: 'B', effort: 'xhigh' });
});
it('rejects a removed card without any original read or send while keeping cancellation available', async () => {
  const f = fixture([], [retro]); await openRetro(f, settings); f.rows('B', []);
  await f.user.click(start());
  expect(screen.getByRole('alert').textContent).toContain('카드가 더 이상 열려 있지 않습니다.');
  expect(f.requests.calls).toHaveLength(1);
  await f.user.click(screen.getByRole('button', { name: '취소' }));
  expect(screen.queryByRole('dialog')).toBeNull();
});
it('blocks start during settings loading/failure and requires an explicit model when no default exists', async () => {
  const f = fixture([], [retro]);
  await f.user.click(await screen.findByRole('button', { name: /Beta 자가개선/ }));
  expect(start().hasAttribute('disabled')).toBe(true);
  await act(async () => f.call('/api/settings').reply({ error: 'settings unavailable' }, 500));
  expect(start().hasAttribute('disabled')).toBe(true); expect(screen.getByRole('alert').textContent).toContain('settings unavailable');
  await f.user.click(screen.getByRole('button', { name: '취소' }));
  await f.user.click(screen.getByRole('button', { name: /Beta 자가개선/ }));
  const second = f.requests.calls.filter(call => call.path === '/api/settings')[1];
  await act(async () => second.reply({ ...settings, roles: {} }));
  expect(start().hasAttribute('disabled')).toBe(true);
  await choose(f, 'claude / C'); expect(start().hasAttribute('disabled')).toBe(false);
  expect(within(screen.getByRole('dialog')).getByText('high')).toBeTruthy();
});
it.each(['provider', 'model', 'unsupported'])('retains stored effort for %s capability failures', async failure => {
  const input = structuredClone(settings);
  if (failure === 'provider') Object.assign(input.models, { status: { claude: { ok: false } } });
  if (failure === 'model') Object.assign(input.models.claude[0], { capability_lookup_failed: true });
  if (failure === 'unsupported') input.models.claude[0].reasoning_efforts = [];
  const f = fixture([], [retro]); await openRetro(f, input); await choose(f, 'claude / B');
  expect(screen.getByRole('dialog').textContent).toContain(failure === 'unsupported' ? '강도 미지원' : '지원 미확인');
  await f.user.click(start()); await replyCard(f);
  expect(body(f.call('/design/send?project=B')).model).toEqual({ provider: 'claude', model: 'B', effort: 'xhigh' });
});
