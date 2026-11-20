import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import {
  accountGroups, accountStatus, accountView, accountViews, applyOrder, balanceText, cliStatus, detailSort,
  keyErrorField, keyPayload, loginAction, loginDone, observation, quotaLines, tokenText, usageSort,
} from './accountsModel';
import type { AccountRow, QuotaRow } from './accountsModel';
import { accounts, initial, providerRows, quotas } from './test-helpers';
import { reorderKeys } from './useAccountReorder';

const ids = (id: string, ...args: unknown[]) => args.length ? `${id}#${args.join(',')}` : id;

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [], t: ids }));

it('tags each account state with its label and only exposes the expandable detail it has', () => {
  expect(accountStatus(accounts[0])).toEqual({ status: 'done', label: '사용 중' });
  expect(accountStatus(accounts[2])).toEqual({ status: 'warn', label: '거부됨', detail: { reason: 'invalid_grant' } });
  expect(accountStatus(accounts[1])).toEqual({ status: 'warn', label: '한도 소진', detail: { until: '2099-01-01T00:00:00Z' } });
  expect(accountStatus({ ...accounts[1], reason: 'credit: none' }).label).toBe('크레딧 소진');
  expect(accountStatus({ ...accounts[0], state: 'idle' })).toEqual({ status: 'pending', label: '대기' });
  expect(accountStatus({ ...accounts[0], state: 'exhausted', until: undefined }).detail).toBeUndefined();
});

it('shows the token expiry only for subscription accounts and keeps an expired one readable', () => {
  const now = Date.parse('2026-01-01T00:00:00Z');
  expect(tokenText(accounts[0], now)).toContain('토큰 만료 {0}#');
  expect(tokenText(accounts[1], now)).toContain('토큰 만료됨 · 다음 사용 때 갱신 ({0})#');
  expect(tokenText(accounts[3], now)).toBe('');
  expect(tokenText({ ...accounts[0], expires_at: '0001-01-01T00:00:00Z' }, now)).toContain('토큰 만료 {0}');
});

it('keeps credits, plan and subscription separate and prefers the quota observation', () => {
  const now = Date.parse('2026-01-01T00:00:00Z');
  const view = accountView(accounts[0], quotas[0], true, undefined, now);
  expect(view.name).toBe('Codex user');
  expect(view.planText).toBe('플랜 {0}#Pro');
  expect(view.creditText).toBe('크레딧 {0}#12.34');
  expect(view.subscriptionExpired).toBe(false);
  expect(view.status.label).toBe('사용 중');
  const expired = accountView(accounts[2], quotas[2], false, undefined, now);
  expect(expired.subscriptionExpired).toBe(true);
  expect(expired.creditText).toBe('크레딧 {0}#0');
  const creditText = (credits: QuotaRow['credits'], state: string) =>
    accountView(accounts[0], { ...quotas[0], credits, credit_state: state }, false, undefined, now).creditText;
  expect(creditText(' ', 'straight')).toBe('');
  expect(creditText(' ', 'usable')).toBe('크레딧 있음');
  expect(creditText('', 'none')).toBe('');
  expect(creditText(null, '')).toBe('');
  expect(creditText(undefined, '')).toBe('');
});

it('marks only full windows with future resets as credits or skipped', () => {
  const now = Date.parse('2026-01-01T00:00:00Z');
  const view = accountView(accounts[0], quotas[0], true, undefined, now);
  const lines = quotaLines(view, now);
  expect(lines.map(line => line.skip)).toEqual(['credits', '']);
  expect(quotaLines(accountView(accounts[0], quotas[0], false, undefined, now), now)[0].skip).toBe('skipped');
  expect(quotaLines(accountView(accounts[0], { ...quotas[0], credit_state: 'none' }, true, undefined, now), now)[0].skip)
    .toBe('skipped');
  const expired = { ...quotas[0], windows: [{ label: '5h', used_percent: 100, resets_at: '2020-01-01T00:00:00Z' }] };
  expect(quotaLines(accountView(accounts[0], expired, false, undefined, now), now)[0].skip).toBe('');
});

it('offers a portal login only where the account has a portal session and reports its pending state', () => {
  const view = (row: AccountRow, portal?: { pending?: boolean }) => accountView(row, undefined, false, portal, 0);
  expect(loginAction(view(accounts[0]))).toEqual({ kind: 'login', label: '다시 로그인', busy: false });
  expect(loginAction({ ...view(accounts[4]), portal: false })).toBeNull();
  expect(loginAction(view({ ...accounts[3], portal: false }))).toEqual({ kind: 'portal', label: '포털 로그인', busy: false });
  expect(loginAction(view({ ...accounts[3], portal: true }))).toEqual({ kind: 'portal', label: '다시 로그인', busy: false });
  expect(loginAction(view(accounts[3], { pending: true })))
    .toEqual({ kind: 'portal', label: '브라우저에서 로그인 중…', busy: true });
});

it('completes a login only for a sequence supplied after the POST and never for an earlier read', () => {
  expect(loginDone({ seq: 10, active: false }, null)).toBe(false);
  expect(loginDone({ seq: 10, active: true }, 10)).toBe(false);
  expect(loginDone({ seq: 9, active: false }, 10)).toBe(false);
  expect(loginDone({ seq: 10, active: false }, 10)).toBe(true);
});

it('keeps a transport error on every row while a provider error only describes tracked observations', () => {
  const [first, second] = accountViews(accounts, quotas, {}, {}, 0);
  expect(observation(first, '')).toBeNull();
  expect(observation(first, 'transport')).toEqual({ error: 'transport', at: '2026-01-01T00:00:00Z' });
  expect(observation(second, '')).toBeNull();
  const untracked = accountView(accounts[2], quotas[2], false, undefined, 0);
  expect(untracked.tracked).toBe(false);
  expect(observation(untracked, '')).toBeNull();
  expect(observation(untracked, 'transport')).toEqual({ error: 'transport', at: undefined });
});

it('groups providers in provider order, keeps CLI rows, and keeps a saved login error', () => {
  const views = accountViews(accounts, quotas, {}, {}, 0);
  const error = { providerId: 'coral', message: 'portal login failed', at: '2026-01-01T00:00:00Z' };
  const groups = accountGroups(providerRows, views, [error]);
  expect(groups.map(group => group.provider.id)).toEqual(['codex', 'claude', 'coral', 'claudecode', 'agy']);
  expect(groups[0].rows.map(row => row.key)).toEqual(['codex', 'codex-2']);
  expect(groups[2].error?.message).toBe('portal login failed');
  // A provider with neither accounts nor an error is not a band of its own.
  expect(accountGroups(providerRows.filter(provider => provider.id === 'hive'), views, [])).toEqual([]);
});

it('describes CLI providers by their terminal command instead of an account list', () => {
  expect(cliStatus(providerRows[4])).toEqual({ status: 'done', label: '연결됨',
    note: '터미널에서 {0}를 실행해 로그인할 수 있습니다.#claude' });
  expect(cliStatus(providerRows[5])).toEqual({ status: 'pending', label: '연결 안 됨',
    note: 'CLI를 설치하고 PATH에 추가한 뒤 터미널에서 {0}를 실행해 로그인하세요.#agy' });
});

it('keeps a pending reorder visible inside its provider and falls back to saved rank', () => {
  const ordered = applyOrder(accounts, { claude: ['claude-2', 'claude'] });
  expect(ordered.filter(account => account.provider === 'claude').map(account => account.key)).toEqual(['claude-2', 'claude']);
  expect(ordered.filter(account => account.provider === 'codex').map(account => account.key)).toEqual(['codex', 'codex-2']);
  const partial = applyOrder(accounts, { claude: ['claude-2'] });
  expect(partial.filter(account => account.provider === 'claude').map(account => account.key)).toEqual(['claude-2', 'claude']);
  expect(applyOrder(accounts, {})).toBe(accounts);
});

it('moves one key to the target place and refuses unknown or identical targets', () => {
  expect(reorderKeys(['a', 'b', 'c'], 'a', 'c')).toEqual(['b', 'c', 'a']);
  expect(reorderKeys(['a', 'b', 'c'], 'c', 'a')).toEqual(['c', 'a', 'b']);
  expect(reorderKeys(['a', 'b'], 'a', 'a')).toBeNull();
  expect(reorderKeys(['a'], 'a', 'b')).toBeNull();
});

it('keeps the workspace field for a provider refusal and the key field for everything else', () => {
  const workspace = '워크스페이스 ID 형식 오류';
  expect(keyErrorField(workspace, [workspace])).toBe('workspace');
  expect(keyErrorField('키가 거부됐습니다', [workspace])).toBe('key');
  expect(keyPayload('claude', 'k', ' wrkspc_1 ')).toEqual({ provider: 'claude', key: 'k', workspace_id: 'wrkspc_1' });
  expect(keyPayload('coral', 'k', ' wrkspc_1 ')).toEqual({ provider: 'coral', key: 'k' });
});

it('sorts usage by the largest window and compares the detail text', () => {
  const views = accountViews(accounts, quotas, {}, {}, 0);
  expect(usageSort(views[0])).toBe(100);
  expect(usageSort(views[3])).toBe(0);
  expect(detailSort(views[0])).toContain('플랜');
  // An API key account has no plan, subscription or credit metadata line; its balance is in the usage cell.
  expect(detailSort(views[4])).toBe('');
});

it('shows the balance with its observation only for tracked accounts', () => {
  const views = accountViews(accounts, quotas, {}, {}, 0);
  expect(balanceText(views[4])).toContain('잔액 {0}#$166.89 · 관측 {0}#');
  expect(balanceText(accountView(accounts[2], { ...quotas[2], credits: '' }, false, undefined, 0))).toBe('API 크레딧');
  expect(balanceText(accountView(accounts[4], { ...quotas[4], credits: '', tracked: false }, false, undefined, 0))).toBe('API 크레딧');
  expect(initial().credits).toEqual({ codex: true });
});
