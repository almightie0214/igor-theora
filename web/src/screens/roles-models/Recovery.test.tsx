import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { initial, mount } from './test-helpers';
import { modelWindowFormId } from './ModelEditor';
import { base } from '../../data/test-helpers';

async function openWindow(f: Awaited<ReturnType<typeof mount>>, key = 'codex:unknown', modelName = 'unknown') {
  const user = userEvent.setup();
  const expand = screen.queryByRole('button', { name: '사용 모델 펼치기' });
  if (expand) await user.click(expand);
  const row = screen.getByRole('checkbox', { name: key }).closest('tr')!;
  await user.click(within(row).getByRole('button', { name: '창 지정' }));
  return { user, row, input: screen.getByRole('textbox', { name: `${modelName} 컨텍스트 창 (토큰)` }) as HTMLInputElement, f };
}
it('recovers the open model window and the next capability payload together after a models conflict', async () => {
  const f = await mount(), { user, input } = await openWindow(f);
  f.state.status = 409;
  f.state.data = { ...f.state.data, revision: 'external', models: { ...f.state.data.models, codex: [{ id: 'unknown', context_tokens: 777 }] } };
  fireEvent.change(input, { target: { value: '555' } });
  fireEvent.keyDown(input, { key: 'Enter' });
  await act(() => f.controller.flush());
  expect(f.controller.getSnapshot().conflict).toBe(1);
  expect(input.value).toBe('777');
  f.state.status = 200;
  await user.click(screen.getByRole('checkbox', { name: 'low' })); await act(() => f.controller.flush());
  expect((f.posts().at(-1)!.body.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(777);
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  const row = screen.getByRole('checkbox', { name: 'codex:unknown' }).closest('tr')!;
  expect(within(row).getByRole('button', { name: '777' })).toBeTruthy();
});
it('does not discard a newer raw window while the older conflict recovery read is in flight', async () => {
  const f = await mount(), { input, user } = await openWindow(f), read = f.deferred<Response>();
  f.state.status = 409; f.state.settingsRead = read.promise;
  fireEvent.change(input, { target: { value: '555' } });
  let work!: Promise<void>;
  act(() => { fireEvent.keyDown(input, { key: 'Enter' }); work = f.controller.flush(); });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings').length).toBe(2));
  f.controller.setPaused(true);
  fireEvent.change(input, { target: { value: '888' } });
  fireEvent.keyDown(input, { key: 'Enter' });
  await act(async () => { read.resolve(Response.json({ ...initial(), revision: 'external' })); await work; });
  expect(input.value).toBe('888');
  expect((f.controller.getSnapshot().saves.get('models')!.payload.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(888);
  expect(f.controller.form<string>(modelWindowFormId('codex:unknown'))?.value).toBe('888');
  await user.keyboard('{Escape}');
  f.controller.clear('models'); f.controller.clearForm(modelWindowFormId('codex:unknown'));
});
it('preserves conflict reload on blur and avoids phantom writes for unshown models while another model is projected', async () => {
  const f = await mount(), { input, user } = await openWindow(f);

  // (1) Blur during in-flight conflict reload must attach instead of aborting reloadConflict or resending stale revision.
  const read = f.deferred<Response>();
  f.state.status = 409;
  f.state.settingsRead = read.promise;
  fireEvent.change(input, { target: { value: '555' } });
  let work!: Promise<void>;
  act(() => { fireEvent.keyDown(input, { key: 'Enter' }); work = f.controller.flush(); });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  fireEvent.blur(input);
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(1);
  await act(async () => {
    read.resolve(Response.json({ ...f.state.data, revision: 'r-ext', models: { ...f.state.data.models, codex: [{ id: 'unknown', context_tokens: 777 }] } }));
    await work;
  });
  expect(f.controller.getSnapshot().conflict).toBe(1);
  expect(input.value).toBe('777');
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(1);

  // (2) After failed auto-reload, Escape/blur closes popover without resending and 새로고침 reloads cleanly.
  f.state.settingsRead = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  input.focus();
  fireEvent.change(input, { target: { value: '666' } });
  fireEvent.keyDown(input, { key: 'Enter' });
  await waitFor(() => expect(f.controller.getSnapshot().saves.get('models')?.phase).toBe('conflict'));
  const postsBeforeReload = f.posts().filter(call => call.path === '/settings/models').length;
  fireEvent.blur(input);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(f.controller.getSnapshot().saves.get('models')?.phase).toBe('conflict');
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(postsBeforeReload);
  const reloadBtn = within(document.getElementById('models-card')!).getByRole('button', { name: '새로고침' });
  f.state.settingsRead = null;
  f.state.data = { ...f.state.data, revision: 'r-reloaded', models: { ...f.state.data.models, codex: [{ id: 'unknown', context_tokens: 888 }] } };
  await user.click(reloadBtn);
  await waitFor(() => expect(f.controller.getSnapshot().saves.get('models')).toBeUndefined());
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(postsBeforeReload);

  // (3) While another model has a projected conflict, typing then clearing an unshown role-used model clears its draft and never posts.
  f.state.settingsRead = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  const { input: unknown2 } = await openWindow(f, 'codex:unknown', 'unknown');
  fireEvent.change(unknown2, { target: { value: '999' } });
  fireEvent.keyDown(unknown2, { key: 'Enter' });
  await waitFor(() => expect(f.controller.getSnapshot().saves.get('models')?.phase).toBe('conflict'));
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

  const postsBeforeRetired = f.posts().filter(call => call.path === '/settings/models').length;
  const { input: retired } = await openWindow(f, 'codex:retired', 'retired');
  expect(retired.value).toBe('');
  fireEvent.change(retired, { target: { value: '1' } });
  fireEvent.change(retired, { target: { value: '' } });
  expect(f.controller.form(modelWindowFormId('codex:retired'))).toBeUndefined();
  fireEvent.blur(retired);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(postsBeforeRetired);
  expect(f.controller.getSnapshot().saves.get('models')?.phase).toBe('conflict');
});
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
