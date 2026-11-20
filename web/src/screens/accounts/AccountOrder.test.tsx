import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { accounts, mount } from './test-helpers';

const names = () => within(screen.getByRole('grid', { name: 'Provider 계정' })).getAllByRole('button')
  .map(button => button.textContent ?? '').filter(text => /Codex user|Codex second|New account/.test(text));
const move = async (user: ReturnType<typeof userEvent.setup>, name: RegExp, key: string) => {
  await user.click(screen.getByRole('button', { name })); await user.keyboard(`{Alt>}{${key}}{/Alt}`);
};
const added = { ...accounts[0], key: 'new', name: 'New account', rank: 1 };

it('settles an accepted preview on the next server read even if an external order arrived first', async () => {
  const f = await mount(), user = userEvent.setup();
  await move(user, /1\. Codex user/, 'ArrowDown');
  await waitFor(() => expect(names().slice(0, 2)).toEqual(['1. Codex second', '2. Codex user']));
  // Another window's later reorder is authoritative, not a reason to retain our preview forever.
  f.state.data = { ...f.state.data, accounts: accounts.map(row => ({ ...row })) };
  await act(async () => { await f.controller.refresh(true); });
  expect(names().slice(0, 2)).toEqual(['1. Codex user', '2. Codex second']);
});
it.each(['add', 'delete'])('invalidates accepted previews when the server account set changes (%s)', async change => {
  const f = await mount(), user = userEvent.setup();
  await move(user, /1\. Codex user/, 'ArrowDown');
  const remote = change === 'add'
    ? [added, { ...accounts[1], rank: 2 }, { ...accounts[0], rank: 3 }, ...accounts.slice(2)]
    : [accounts[0], ...accounts.slice(2)];
  f.state.data = { ...f.state.data, accounts: remote };
  await act(async () => { await f.controller.refresh(true); });
  expect(names()).toEqual(change === 'add' ? ['1. New account', '2. Codex second', '3. Codex user'] : ['1. Codex user']);
  if (change === 'add') {
    await move(user, /1\. New account/, 'ArrowDown');
    expect(f.posts().at(-1)?.body.accounts).toEqual(['codex-2', 'new', 'codex']);
  }
});
it.each(['add', 'delete'])('does not dispatch a queued order for an account set invalidated during its predecessor (%s)', async change => {
  const held = deferred<Response>(), f = await mount(undefined, value => { value.state.post = held.promise; });
  const user = userEvent.setup();
  await move(user, /1\. Codex user/, 'ArrowDown');
  await move(user, /2\. Codex user/, 'ArrowUp');
  expect(f.posts()).toHaveLength(1);
  f.state.data = { ...f.state.data, accounts: change === 'add' ? [added, { ...accounts[0], rank: 2 }, { ...accounts[1], rank: 3 }, ...accounts.slice(2)] : [accounts[0], ...accounts.slice(2)] };
  await act(async () => { await f.controller.refresh(true); });
  f.state.post = null; await act(async () => held.resolve(Response.json({})));
  expect(f.posts()).toHaveLength(1);
  expect(names()).toEqual(change === 'add' ? ['1. New account', '2. Codex user', '3. Codex second'] : ['1. Codex user']);
});
it('serializes rapid orders and lets a late predecessor completion preserve the newer preview', async () => {
  const held = deferred<Response>(), f = await mount(undefined, value => { value.state.post = held.promise; });
  const user = userEvent.setup();
  await move(user, /1\. Codex user/, 'ArrowDown'); await move(user, /2\. Codex user/, 'ArrowUp');
  expect(f.posts()).toHaveLength(1);
  f.state.post = null; await act(async () => held.resolve(Response.json({})));
  await waitFor(() => expect(f.posts()).toHaveLength(2));
  expect(f.posts().map(post => post.body.accounts)).toEqual([['codex-2', 'codex'], ['codex', 'codex-2']]);
  expect(names().slice(0, 2)).toEqual(['1. Codex user', '2. Codex second']);
});
