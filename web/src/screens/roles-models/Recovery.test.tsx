import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { initial, mount } from './test-helpers';
import { base } from '../../data/test-helpers';

async function openWindow(f: Awaited<ReturnType<typeof mount>>) {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  const row = screen.getByRole('checkbox', { name: 'codex:unknown' }).closest('tr')!;
  await user.click(within(row).getByRole('button', { name: '창 지정' }));
  return { user, row, input: screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }) as HTMLInputElement, f };
}
it('recovers the open model window and the next capability payload together after a models conflict', async () => {
  const f = await mount(), { user, input } = await openWindow(f);
  f.state.status = 409;
  f.state.data = { ...f.state.data, revision: 'external', models: { ...f.state.data.models, codex: [{ id: 'unknown', context_tokens: 777 }] } };
  fireEvent.change(input, { target: { value: '555' } });
  await act(() => f.controller.flush());
  expect(f.controller.getSnapshot().conflict).toBe(1);
  expect(input.value).toBe('777');
  f.state.status = 200;
  await user.click(screen.getByRole('checkbox', { name: 'low' })); await act(() => f.controller.flush());
  expect((f.posts().at(-1)!.body.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(777);
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  const row = screen.getByRole('checkbox', { name: 'codex:unknown' }).closest('tr')!;
  expect(within(row).getByRole('button', { name: '777' })).toBeTruthy();
}, 10000);
it('does not discard a newer raw window while the older conflict recovery read is in flight', async () => {
  const f = await mount(), { input, user } = await openWindow(f), read = f.deferred<Response>();
  f.state.status = 409; f.state.settingsRead = read.promise;
  fireEvent.change(input, { target: { value: '555' } });
  let work!: Promise<void>;
  act(() => { work = f.controller.flush(); });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings').length).toBe(2));
  f.controller.setPaused(true);
  fireEvent.change(input, { target: { value: '888' } });
  await act(async () => { read.resolve(Response.json({ ...initial(), revision: 'external' })); await work; });
  expect(input.value).toBe('888');
  expect((f.controller.getSnapshot().saves.get('models')!.payload.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(888);
  expect(f.controller.form<Record<string, string>>('models')?.value['codex:unknown']).toBe('888');
  await user.keyboard('{Escape}');
  f.controller.clear('models'); f.controller.clearForm('models');
}, 10000);
const role = () => within(screen.getByRole('grid', { name: '역할별 모델' })).getByRole('row', { name: /sol 모델/ });
it('updates rejected, exhausted and cleared role badges from quotas tables and fresh bases', async () => {
  const f = await mount();
  const refresh = () => act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  f.state.quotas = [{ provider: 'codex', connected: true, state: 'rejected' }]; refresh();
  await waitFor(() => expect(role().textContent).toContain('거부됨'));
  const held = f.deferred<Response>(); f.state.quotaRead = held.promise;
  refresh(); expect(role().textContent).toContain('거부됨');
  const until = new Date(Date.now() + 3600000).toISOString();
  await act(async () => held.resolve(Response.json([{ provider: 'codex', connected: true, state: 'exhausted', until }])));
  await waitFor(() => expect(role().textContent).toContain('한도 소진'));
  f.state.quotaRead = null; f.state.quotas = [{ provider: 'codex', connected: true }];
  act(() => f.store.base(base('A')));
  await waitFor(() => expect(role().textContent).not.toContain('한도 소진'));
  expect(role().textContent).not.toContain('거부됨');
});
it('does not read hidden quotas, retains a failed refresh and resynchronizes on re-entry', async () => {
  const f = await mount();
  const reads = () => f.calls.filter(call => call.path === '/api/quotas').length;
  const before = reads();
  act(() => f.store.setVisible(false));
  f.state.quotas = [{ provider: 'codex', connected: true, state: 'rejected' }];
  act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  expect(reads()).toBe(before);
  act(() => f.store.setVisible(true)); await waitFor(() => expect(role().textContent).toContain('거부됨'));
  f.state.quotaRead = Promise.resolve(Response.json({ error: 'quota read failed' }, { status: 500 }));
  act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await screen.findByText(/quota read failed/); expect(role().textContent).toContain('거부됨');
  f.state.quotaRead = null; f.state.quotas = [];
  await userEvent.setup().click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(role().textContent).not.toContain('거부됨'));
});
