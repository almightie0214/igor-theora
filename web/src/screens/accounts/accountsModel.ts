import { t } from '../../app/language';
import type { Status } from '../../parts/controls';
import { dateAt, quotaCredits, stamp } from '../usage/charts/time';

export type ProviderInfo = {
  readonly id: string; readonly name?: string; readonly login?: boolean; readonly key?: boolean;
  readonly cli?: boolean; readonly command?: string; readonly connected?: boolean;
  readonly accounts?: boolean; readonly adding?: boolean;
};
export type PortalLogin = { readonly pending?: boolean; readonly error?: string };
export type LoginState = { readonly seq: number; readonly active: boolean };
export type LoginError = { readonly providerId: string; readonly message: string; readonly at: string };
/** /api/settings carries the server's provider id, not the display name. */
export type LoginErrorBody = { readonly provider: string; readonly message: string; readonly at: string };
export type QuotaWindow = {
  readonly label: string; readonly label_text?: string; readonly used_percent: number;
  readonly resets_at: string; readonly severity?: string;
};
/** /api/settings account row: public credential metadata only, never the key itself. */
export type AccountRow = {
  readonly provider: string; readonly key: string; readonly rank: number; readonly name?: string; readonly kind?: string;
  readonly connected?: boolean; readonly account_id?: string; readonly expires_at?: string | null; readonly plan?: string;
  readonly subscription_until?: string; readonly state?: string; readonly until?: string; readonly reason?: string;
  readonly error?: string; readonly tracked?: boolean; readonly portal?: boolean; readonly active?: boolean;
};
/** /api/quotas row: the last observation kept for one account key. */
export type QuotaRow = {
  readonly provider: string; readonly key: string; readonly tracked?: boolean; readonly plan?: string;
  readonly credits?: string | number | null; readonly credit_state?: string;
  readonly windows?: readonly QuotaWindow[] | null; readonly observed_at?: string; readonly error?: string;
};
export type AccountsData = {
  readonly accounts?: readonly AccountRow[];
  readonly credits?: Readonly<Record<string, boolean>>;
  readonly login?: LoginState;
  readonly login_error?: LoginErrorBody | null;
  readonly agy_refresh_error?: string;
  readonly portal_logins?: Readonly<Record<string, PortalLogin>>;
};
export type StatusView = {
  readonly status: Status; readonly label: string;
  readonly detail?: { readonly reason?: string; readonly until?: string };
};

export function accountStatus(account: AccountRow): StatusView {
  if (account.state === 'rejected') {
    return { status: 'warn', label: t('거부됨'), detail: { reason: account.reason ?? '' } };
  }
  if (account.state === 'exhausted') {
    return {
      status: 'warn',
      label: account.reason?.startsWith('credit:') ? t('크레딧 소진') : t('한도 소진'),
      detail: account.until ? { until: account.until } : undefined,
    };
  }
  return (account.provider === 'agy' ? account.active === true : account.state === 'active')
    ? { status: 'done', label: t('사용 중') }
    : { status: 'pending', label: t('대기') };
}

export function tokenText(account: AccountRow, now: number) {
  if (account.kind === 'api_key' || account.provider === 'agy') return '';
  const at = String(account.expires_at ?? '');
  const past = Boolean(at) && !at.startsWith('0001') && Date.parse(at) < now;
  return past ? t('토큰 만료됨 · 다음 사용 때 갱신 ({0})', stamp(at)) : t('토큰 만료 {0}', stamp(at));
}

export type AccountView = {
  readonly account: AccountRow; readonly quota?: QuotaRow;
  readonly provider: string; readonly key: string; readonly rank: number; readonly name: string;
  readonly apiKey: boolean; readonly portal: boolean; readonly tracked: boolean;
  readonly portalLogin?: PortalLogin; readonly status: StatusView; readonly token: string;
  readonly creditsEnabled: boolean; readonly planText: string; readonly subscriptionText: string;
  readonly subscriptionExpired: boolean; readonly creditText: string;
  readonly windows: readonly QuotaWindow[];
};

function creditText(kind: string | undefined, credits: string | number | null | undefined, state?: string) {
  if (kind === 'api_key') return '';
  if (credits != null && String(credits).trim() !== '') return t('크레딧 {0}', quotaCredits(credits));
  return state === 'usable' ? t('크레딧 있음') : '';
}

export function accountView(account: AccountRow, quota: QuotaRow | undefined, credits: boolean,
  portalLogin: PortalLogin | undefined, now: number): AccountView {
  const apiKey = account.kind === 'api_key';
  return {
    account, quota, provider: account.provider, key: account.key, rank: account.rank,
    name: account.name || t('계정 {0}', account.rank),
    apiKey: account.kind === 'api_key', portal: Object.hasOwn(account, 'portal'),
    tracked: (quota?.tracked ?? account.tracked) !== false, portalLogin,
    status: accountStatus(account), token: tokenText(account, now), creditsEnabled: credits,
    ...subscription(account, quota, now),
    creditText: creditText(account.kind, quota?.credits, quota?.credit_state),
    windows: account.connected && !apiKey ? quota?.windows ?? [] : [],
  };
}

function subscription(account: AccountRow, quota: QuotaRow | undefined, now: number) {
  const until = dateAt(account.subscription_until), plan = quota?.plan || account.plan || '';
  if (account.kind === 'api_key') return { planText: '', subscriptionText: '', subscriptionExpired: false };
  return { planText: plan ? t('플랜 {0}', plan) : '',
    subscriptionText: account.subscription_until ? t('구독 만료 {0}', stamp(account.subscription_until)) : '',
    subscriptionExpired: until !== null && until.getTime() <= now };
}

export function sameAccounts(left: readonly string[], right: readonly string[]) {
  return left.length === right.length && left.every(key => right.includes(key));
}

/** A preview never reorders a different account set than the one it was created for. */
export function applyOrder(accounts: readonly AccountRow[], previews: Readonly<Record<string, readonly string[]>>) {
  const orders = Object.fromEntries(Object.entries(previews).filter(([provider, keys]) =>
    sameAccounts(keys, accounts.filter(row => row.provider === provider).map(row => row.key))));
  if (!Object.keys(orders).length) return accounts;
  const position = (account: AccountRow) => {
    const index = orders[account.provider]?.indexOf(account.key) ?? -1;
    return index < 0 ? Number.MAX_SAFE_INTEGER : index;
  };
  const ranks = new Map<string, number>();
  return [...accounts].sort((left, right) => left.provider.localeCompare(right.provider)
    || position(left) - position(right) || left.rank - right.rank).map(account => {
    const rank = (ranks.get(account.provider) ?? 0) + 1;
    ranks.set(account.provider, rank);
    return orders[account.provider] ? { ...account, rank } : account;
  });
}

export function accountViews(accounts: readonly AccountRow[], quotas: readonly QuotaRow[],
  credits: Readonly<Record<string, boolean>>, portalLogins: Readonly<Record<string, PortalLogin>>, now: number) {
  return accounts.map(account => accountView(account, quotas.find(row => row.key === account.key),
    credits[account.key] === true, portalLogins[account.key], now));
}

export function balanceText(view: AccountView) {
  const value = view.quota?.credits != null && String(view.quota.credits).trim() !== ''
    ? t('잔액 {0}', quotaCredits(view.quota.credits)) : t('API 크레딧');
  const observed = view.quota?.observed_at;
  return view.tracked && observed ? `${value} · ${t('관측 {0}', stamp(observed))}` : value;
}

export type QuotaLine = { readonly id: string; readonly skip: '' | 'credits' | 'skipped' };

function skipChip(view: AccountView, window: QuotaWindow, now: number): QuotaLine['skip'] {
  if (window.used_percent < 100 || !(Date.parse(window.resets_at) > now)) return '';
  return view.creditsEnabled && view.quota?.credit_state !== 'none' ? 'credits' : 'skipped';
}

export function quotaLines(view: AccountView, now: number): QuotaLine[] {
  return view.windows.map((window, index) => ({ id: `${window.label}:${index}`, skip: skipChip(view, window, now) }));
}

export type LoginAction = { readonly kind: 'login' | 'portal'; readonly label: string; readonly busy: boolean };

/** An API key account signs in again only through its provider portal session. */
export function loginAction(view: AccountView): LoginAction | null {
  if (view.provider === 'agy') return null;
  if (!view.apiKey) return { kind: 'login', label: t('다시 로그인'), busy: false };
  if (!view.portal) return null;
  if (view.portalLogin?.pending) return { kind: 'portal', label: t('브라우저에서 로그인 중…'), busy: true };
  return { kind: 'portal', label: view.account.portal ? t('다시 로그인') : t('포털 로그인'), busy: false };
}

/** The POST supplies the login identity; reads taken before it never complete the login. */
export function loginDone(login: LoginState | undefined, seq: number | null) {
  return !!login && seq !== null && login.seq >= seq && !login.active;
}

export function keyErrorField(message: string, list: readonly string[]): 'key' | 'workspace' {
  return list.includes(message) ? 'workspace' : 'key';
}

export function keyPayload(provider: string, key: string, workspace: string) {
  return { provider, key, ...(provider === 'claude' ? { workspace_id: workspace.trim() } : {}) };
}

export type CliStatus = { readonly status: Status; readonly label: string; readonly note: string };

export function cliStatus(provider: ProviderInfo): CliStatus {
  const command = provider.command || provider.id;
  return provider.connected
    ? { status: 'done', label: t('연결됨'), note: t('터미널에서 {0}를 실행해 로그인할 수 있습니다.', command) }
    : { status: 'pending', label: t('연결 안 됨'),
      note: t('CLI를 설치하고 PATH에 추가한 뒤 터미널에서 {0}를 실행해 로그인하세요.', command) };
}

export type AccountGroup = {
  readonly provider: ProviderInfo; readonly label: string; readonly rows: readonly AccountView[];
  readonly count?: number; readonly cli?: CliStatus; readonly error?: LoginError;
};

/** Groups follow provider order and skip providers with neither accounts nor a saved login error. */
export function accountGroups(providers: readonly ProviderInfo[], views: readonly AccountView[],
  errors: readonly LoginError[]): AccountGroup[] {
  const groups: AccountGroup[] = [];
  for (const provider of providers) {
    const label = provider.name || provider.id;
    const rows = views.filter(view => view.provider === provider.id);
    if (provider.cli) {
      groups.push({ provider, label, rows, count: rows.length || undefined, cli: rows.length ? undefined : cliStatus(provider) }); continue;
    }
    const error = errors.find(item => item.providerId === provider.id);
    if (rows.length || error) groups.push({ provider, label, rows, count: rows.length || undefined, error });
  }
  return groups;
}

export function providerChoices(providers: readonly ProviderInfo[]) {
  return providers.filter(provider => !provider.cli && (provider.login || provider.key));
}

export function loginErrors(data: AccountsData): LoginError[] {
  const error = data.login_error;
  return error?.message ? [{ providerId: error.provider, message: error.message, at: error.at }] : [];
}

/** A transport error applies to every row; a provider error only describes tracked observations. */
export function observation(view: AccountView, readError: string) {
  const issue = readError || (view.tracked ? view.quota?.error : undefined);
  if (!issue) return null;
  return { error: issue, at: dateAt(view.quota?.observed_at) ? view.quota?.observed_at : undefined };
}

export function usageSort(view: AccountView) {
  return view.apiKey ? 0 : Math.max(0, ...view.windows.map(window => window.used_percent || 0));
}

export function detailSort(view: AccountView) {
  return [view.planText, view.subscriptionText, view.creditText].filter(Boolean).join(' ');
}

export function nameSort(view: AccountView) {
  return `${view.rank}. ${view.name}`;
}
