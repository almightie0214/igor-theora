import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { applyLanguage, t } from '../../app/language';
import { agyAccounts, agyProvider, agyQuotas, initial, mount, providerRows } from './test-helpers';

const localeTables = import.meta.glob<Record<string, string>>('../../../../core/lang/*/*.json', { eager: true, import: 'default' });
const notice = '터미널에서 agy를 실행해 로그인한 뒤 로그인 완료를 누르세요.';
const providers = (adding = false, supported = true) => [
  ...providerRows.filter(provider => provider.id !== 'agy'), { ...agyProvider, adding, accounts: supported },
];
const data = () => ({ ...initial(), accounts: agyAccounts });

function selectLanguage(locale: string) {
  const prefix = `../../../../core/lang/${locale}/`;
  const entries = Object.entries(localeTables).filter(([path]) => path.startsWith(prefix));
  if (entries.length === 0) throw new Error(`missing language tables for ${locale}`);
  const messages = Object.assign({}, ...entries.map(([, table]) => table)) as Record<string, string>;
  applyLanguage({ langCode: locale, languages: [], t: (id, ...args) => (messages[id] || id)
    .replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  return messages;
}

it.each(['en', 'ja', 'zh-Hans', 'zh-Hant'])('uses the selected %s language for terminal login and rejection guidance', async locale => {
  const f = await mount({ ...data(), accounts: [{ ...agyAccounts[0], state: 'rejected' }] }, undefined, false, providers());
  const messages = selectLanguage(locale);
  act(() => f.store.rows({ source: 'A', providers: providers(true) }));
  expect(await screen.findByText(t('터미널에서 {0}를 실행해 로그인한 뒤 로그인 완료를 누르세요.', 'agy'))).toBeTruthy();
  expect(screen.getByRole('button', { name: messages['로그인 완료'] })).toBeTruthy();
  expect(screen.getByRole('button', { name: t('추가') })).toBeTruthy();
  expect(screen.getByText(messages['이 로그인이 더는 유효하지 않습니다. 추가로 다시 로그인하세요'])).toBeTruthy();
  // A rejected slot account still identifies the actual slot separately from credential validity.
  expect(screen.getByText(t('사용 중'))).toBeTruthy();
});

it.each([false, true])('shows a refresh failure without attributing it to account observations (registered=%s) and clears it on success', async registered => {
  const f = await mount({ ...initial(), accounts: registered ? agyAccounts : [] }, value => {
    value.state.quotas = registered ? agyQuotas : [];
  }, true, providers());
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '계정 정보 새로고침' }));
  const error = 'Cannot query agy usage · Query timed out';
  f.state.data = { ...f.state.data, agy_refresh_error: error };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect((await screen.findByRole('alert')).textContent).toContain(error);
  if (registered) expect(screen.getAllByText('10%').length).toBeGreaterThan(0);
  else expect(screen.queryByRole('row', { name: /first@example.test/ })).toBeNull();
  f.state.data = { ...f.state.data, agy_refresh_error: '' };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
});

it('renders server-localized quota errors, account errors and rejection reasons without changing their detail', async () => {
  const reason = 'This sign-in is no longer valid. Use Add to sign in again.';
  const quotaError = 'Cannot query agy usage: Query timed out (fixture detail)';
  const accountError = 'Cannot read or save agy login slot data';
  const f = await mount({ ...data(), accounts: [{ ...agyAccounts[0], state: 'rejected', reason },
    { ...agyAccounts[1], error: accountError }] }, value => {
    value.state.quotas = [{ ...agyQuotas[0], error: quotaError }, agyQuotas[1]];
  }, false, providers());
  const user = userEvent.setup();
  selectLanguage('en');
  act(() => f.store.rows({ source: 'A', providers: providers(true) }));
  await user.click(await screen.findByRole('button', { name: t('거부됨') }));
  expect(screen.getByText(reason, { selector: '[data-user]' })).toBeTruthy();
  expect(await screen.findByText(quotaError)).toBeTruthy();
  expect(screen.getByText(accountError)).toBeTruthy();
});

it('renders two agy accounts with four server-labelled windows, their observation times and only the slot active marker', async () => {
  await mount(data(), f => { f.state.quotas = agyQuotas; }, false, providers());
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  for (const [index, account] of agyAccounts.entries()) {
    const row = within(grid).getByRole('row', { name: new RegExp(account.name!) });
    for (const window of agyQuotas[index].windows!) {
      expect(within(row).getByRole('button', { name: window.label_text })).toBeTruthy();
      expect(within(row).getByText(`${window.used_percent}%`)).toBeTruthy();
    }
    expect(row.querySelector('time[datetime="2099-02-01T00:00:00.000Z"]')).not.toBeNull();
    expect(row.querySelector(`time[datetime="2026-01-0${index + 1}T00:00:00.000Z"]`)).not.toBeNull();
    expect(within(row).queryByText('사용 중') !== null).toBe(index === 0);
    expect(within(row).queryByRole('button', { name: '다시 로그인' })).toBeNull();
    expect(within(row).queryByRole('button', { name: '한도 뒤 크레딧' })).toBeNull();
    expect(within(row).getByRole('button', { name: '연결 해제' })).toBeTruthy();
    expect(row.textContent).not.toContain('토큰 만료');
  }
  expect(within(grid).getAllByText('사용 중')).toHaveLength(1);
});

it('adds from an empty CLI band, prevents duplicate writes and adopts before rereading the account list', async () => {
  const user = userEvent.setup(), held = deferred<Response>();
  const f = await mount({ ...initial(), accounts: [] }, value => { value.state.post = held.promise; }, false, providers());
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  expect(within(grid).getByText('터미널에서 agy를 실행해 로그인할 수 있습니다.')).toBeTruthy();
  const add = within(grid).getByRole('button', { name: '추가' });
  await user.click(add); await user.click(add);
  expect(f.posts()).toEqual([{ path: '/provider/cli/add', method: 'POST', body: { provider: 'agy' } }]);
  const before = f.calls.filter(call => call.path === '/api/settings').length;
  await act(async () => held.resolve(Response.json({ command: 'agy' })));
  expect(await screen.findByText(notice)).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(before + 1);
  f.state.post = null; f.state.data = data();
  await user.click(screen.getByRole('button', { name: '로그인 완료' }));
  expect(f.posts().map(call => call.path)).toEqual(['/provider/cli/add', '/provider/cli/adopt']);
  expect(f.posts()[1].body).toEqual({ provider: 'agy' });
  expect(await screen.findByRole('button', { name: '1. first@example.test' })).toBeTruthy();
  expect(screen.queryByText(notice)).toBeNull();
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(before + 2);
});

it('opens a persisted adding state and cancels its occupancy before rereading', async () => {
  const user = userEvent.setup();
  const f = await mount(data(), undefined, false, providers(true));
  expect(await screen.findByText(notice)).toBeTruthy();
  const before = f.calls.filter(call => call.path === '/api/settings').length;
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect(f.posts()).toEqual([{ path: '/provider/cli/cancel', method: 'POST', body: { provider: 'agy' } }]);
  expect(screen.queryByText(notice)).toBeNull();
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(before + 1);
});

it.each(['add', 'adopt', 'cancel'] as const)('keeps the exact 409 message for %s and allows retry', async action => {
  const user = userEvent.setup(), error = action === 'add' ? 'agy 작업이 끝난 뒤 추가할 수 있다' : '아직 로그인되지 않았다';
  const f = await mount(data(), value => { value.state.postStatus = 409; value.state.postBody = error; }, false, providers(action !== 'add'));
  const button = () => screen.getByRole('button', { name: action === 'add' ? '추가' : action === 'adopt' ? '로그인 완료' : '취소' });
  await user.click(button());
  expect((await screen.findByRole('alert')).textContent).toBe(error);
  expect(f.posts()).toHaveLength(1);
  expect(screen.queryByText(notice) !== null).toBe(action !== 'add');
  f.state.postStatus = 200;
  await user.click(button());
  await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
  expect(f.posts().map(call => call.path)).toEqual([`/provider/cli/${action}`, `/provider/cli/${action}`]);
});

it('does not offer CLI account management when unsupported and leaves Claude Code installation guidance alone', async () => {
  await mount(undefined, undefined, false, providers(false, false));
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  expect(within(grid).queryByRole('button', { name: '추가' })).toBeNull();
  expect(within(grid).getByText('Claude Code CLI')).toBeTruthy();
  expect(within(grid).getByText('터미널에서 claude를 실행해 로그인할 수 있습니다.')).toBeTruthy();
});

it('routes agy order and disconnect through the existing account commands and explains a rejected credential', async () => {
  const user = userEvent.setup();
  const f = await mount({ ...data(), accounts: [agyAccounts[0], { ...agyAccounts[1], state: 'rejected' }] }, undefined, false, providers());
  const row = await screen.findByRole('row', { name: /second@example.test/ });
  expect(within(row).getByText('이 로그인이 더는 유효하지 않습니다. 추가로 다시 로그인하세요')).toBeTruthy();
  expect(within(row).queryByRole('button', { name: '다시 로그인' })).toBeNull();
  await user.click(within(row).getByRole('button', { name: '2. second@example.test' }));
  await user.keyboard('{Alt>}{ArrowUp}{/Alt}');
  await waitFor(() => expect(f.posts()[0]).toEqual({ path: '/provider/order', method: 'POST', body: { provider: 'agy', accounts: ['agy-2', 'agy'] } }));
  await user.click(within(row).getByRole('button', { name: '연결 해제' }));
  await user.click(await screen.findByRole('button', { name: '해제' }));
  expect(f.posts()[1]).toEqual({ path: '/provider/disconnect', method: 'POST', body: { provider: 'agy', account: 'agy-2' } });
});

it('clears the accepted adding preview when a later server observation completes login elsewhere', async () => {
  const user = userEvent.setup(), f = await mount(data(), undefined, false, providers());
  await user.click(await screen.findByRole('button', { name: '추가' }));
  expect(await screen.findByText(notice)).toBeTruthy();
  act(() => f.store.rows({ source: 'A', providers: providers(true) }));
  act(() => f.store.rows({ source: 'A', providers: providers(false) }));
  expect(screen.queryByText(notice)).toBeNull();
});
