import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { base, deferred } from '../../data/test-helpers';
import { accounts, initial, mount, providerRows } from './test-helpers';

it('joins observations only to current account keys, hides disconnected windows and API-key plan metadata', async () => {
  const data = initial();
  const f = await mount({ ...data, accounts: data.accounts?.map(row => row.key === 'codex' ? { ...row, connected: false }
    : row.key === 'coral' ? { ...row, plan: 'hidden plan', subscription_until: '2099-01-01T00:00:00Z' } : row) });
  const disconnected = screen.getByRole('row', { name: /Codex user/ });
  expect(within(disconnected).getByText('한도 정보 없음')).toBeTruthy();
  expect(within(disconnected).queryByText('100%')).toBeNull();
  expect(within(screen.getByRole('row', { name: /Coral key/ })).queryByText(/hidden plan|구독 만료/)).toBeNull();
  f.state.quotas = [...f.state.quotas, { key: 'removed', provider: 'hive', credits: '99' }];
  act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  expect(screen.queryByRole('row', { name: /removed/ })).toBeNull();
});

it('keeps the last quota observation after a read failure and retries only the quota GET', async () => {
  const f = await mount(), user = userEvent.setup();
  const row = screen.getByRole('row', { name: /Codex user/ });
  await within(row).findByText('100%');
  f.state.quotaStatus = 500;
  act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await screen.findByRole('button', { name: '다시 시도' });
  expect(within(row).getByText('100%')).toBeTruthy();
  const before = f.calls.length;
  f.state.quotaStatus = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(f.calls.slice(before).map(call => [call.method, call.path])).toEqual([['GET', '/api/quotas']]);
});

it('preserves key drafts, name expansion, focus and identity through SSE and renders server text as text', async () => {
  const hostile = '<img src=x onerror=alert(1)>', data = initial();
  const f = await mount({ ...data, accounts: [{ ...accounts[0], name: hostile, reason: hostile, state: 'rejected' }] });
  const user = userEvent.setup(), name = screen.getByRole('button', { name: `1. ${hostile}` });
  await user.click(name); expect(name.getAttribute('aria-expanded')).toBe('true');
  const row = name.closest('tr')!;
  await user.click(within(row).getByRole('button', { name: '거부됨' }));
  expect(within(row).getByText(hostile, { selector: '[data-user]' })).toBeTruthy();
  expect(row.querySelector('img')).toBeNull();
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  await user.click(screen.getByRole('button', { name: 'Claude API 키' }));
  const input = screen.getByLabelText('API 키') as HTMLInputElement;
  await user.type(input, 'secret'); input.setSelectionRange(1, 3, 'backward');
  act(() => f.store.tables({ project: 'A', tables: ['quotas'] }));
  expect(screen.getByLabelText('API 키')).toBe(input);
  expect(input.value).toBe('secret'); expect(input.selectionStart).toBe(1); expect(document.activeElement).toBe(input);
  await user.keyboard('{Escape}');
  expect(screen.getByRole('button', { name: `1. ${hostile}` })).toBe(name);
  expect(name.getAttribute('aria-expanded')).toBe('true');
});

it('aborts and hides the previous project quota response when switching projects', async () => {
  const fromA = deferred<Response>(), fromB = deferred<Response>();
  const f = await mount(initial(), value => { value.state.quotaRead = fromA.promise; });
  expect(f.quotaSignals).toHaveLength(1);
  const seedProject = (id: string) => {
    const entry = base(id).sources[0];
    return { sources: [{ ...entry, current: true, snapshot: { ...entry.snapshot, providers: providerRows } }] };
  };
  f.state.quotaRead = fromB.promise;
  act(() => f.store.base(seedProject('B')));
  expect(f.quotaSignals).toHaveLength(2);
  expect(f.quotaSignals[0]?.aborted).toBe(true);
  await act(async () => fromA.resolve(Response.json([{
    provider: 'codex', key: 'codex', tracked: true, observed_at: '2026-01-01T00:00:00Z',
    windows: [{ label: '5h', label_text: '5h', used_percent: 99, resets_at: '2099-02-01T00:00:00Z' }],
  }])));
  const row = screen.getByRole('row', { name: /Codex user/ });
  expect(within(row).queryByText('99%')).toBeNull();
  await act(async () => fromB.resolve(Response.json([{
    provider: 'codex', key: 'codex', tracked: true, observed_at: '2026-01-01T00:00:00Z',
    windows: [{ label: '5h', label_text: '5h', used_percent: 42, resets_at: '2099-02-01T00:00:00Z' }],
  }])));
  await within(row).findByText('42%');
  expect(within(row).queryByText('99%')).toBeNull();
  const fromC = deferred<Response>(); f.state.quotaRead = fromC.promise;
  act(() => f.store.base(seedProject('C')));
  expect(within(row).queryByText('42%')).toBeNull();
});
