import { useState } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { IconButton, IconToggle, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { ConfirmDialog, Popover } from '../../parts/surfaces';
import { QuotaBar, TimeTag, formatNodes } from '../usage/charts/UsageReads';
import { balanceText, loginAction, observation, quotaLines } from './accountsModel';
import type { AccountView, LoginAction } from './accountsModel';

export type AccountActions = {
  readonly loginBusy: boolean;
  readonly login: (provider: string, account: string) => Promise<void>;
  readonly portal: (view: AccountView) => Promise<void>;
  readonly credits: (view: AccountView, allow: boolean) => Promise<void>;
  readonly disconnect: (view: AccountView) => Promise<void>;
  readonly creditState: (key: string) => { error: string; busy: boolean; retry: () => void };
};

/** A long name opens in place, so the row keeps one line and the reading path stays in the cell. */
export function AccountName({ view, now, ordered = true, dragging, dropTarget }: {
  view: AccountView; now: number; ordered?: boolean; dragging?: boolean; dropTarget?: boolean;
}) {
  const [open, setOpen] = useState(false);
  return <span className="accounts-identity" data-expanded={open || undefined} data-drag-source={dragging || undefined} data-drop-target={dropTarget || undefined}>
    <IconButton className="accounts-order" label={t('순서 이동')} icon="grip" isDisabled={!ordered}
      data-account-order={view.key} data-account-provider={view.provider}
      aria-description={ordered ? t('드래그로 순서 변경 · Alt+위/아래') : t('기본 순서에서만 순서를 바꿀 수 있습니다')} />
    <AriaButton className="accounts-name" aria-expanded={open} onPress={() => setOpen(!open)}>
      <span data-user>{`${view.rank}. ${view.name}`}</span>
    </AriaButton>
    <AccountStatus view={view} now={now} />
    {view.account.active && (view.account.state === 'rejected' || view.account.state === 'exhausted') && <StatusIndicator status="done" label={t('사용 중')} />}
    {!view.account.connected && <small>{t('연결 안 됨')}</small>}
  </span>;
}

function AccountStatus({ view, now }: { view: AccountView; now: number }) {
  const [open, setOpen] = useState(false);
  const detail = view.status.detail;
  if (!detail) return <StatusIndicator status={view.status.status} label={view.status.label} />;
  return <span className="accounts-status">
    <AriaButton className="accounts-status-toggle" aria-expanded={open} onPress={() => setOpen(!open)}>
      <StatusIndicator status={view.status.status} label={view.status.label} />
    </AriaButton>
    {open && <span className="accounts-status-detail">{detail.reason !== undefined
      ? <>{view.provider !== 'agy' && t('다시 로그인 필요')} <span data-user>{detail.reason}</span></>
      : formatNodes(t('{0}까지', '{0}'), <TimeTag at={detail.until!} now={now} />)}</span>}
  </span>;
}

export function AccountIdentity({ view, now, ordered, dragging, dropTarget }: {
  view: AccountView; now: number; ordered: boolean; dragging?: boolean; dropTarget?: boolean;
}) {
  const details = [view.account.account_id, view.token].filter(Boolean).join(' · ');
  return <>
    <AccountName view={view} now={now} ordered={ordered} dragging={dragging} dropTarget={dropTarget} />
    {details && <details className="accounts-meta"><summary>{t('상세')}</summary><span>{details}</span></details>}
    {view.provider === 'agy' && view.account.state === 'rejected' && <p className="accounts-error">
      {t('이 로그인이 더는 유효하지 않습니다. 추가로 다시 로그인하세요')}
    </p>}
    {view.account.error && <p className="accounts-error" role="alert">{view.account.error}</p>}
    {view.portalLogin?.error && <p className="accounts-error" role="alert">{view.portalLogin.error}</p>}
  </>;
}

export function AccountUsage({ view, now, readError }: { view: AccountView; now: number; readError: string }) {
  const issue = observation(view, readError);
  if (view.apiKey) {
    return <div className="accounts-usage">
      <small>{balanceText(view)}</small>
      {issue && <Observation issue={issue} now={now} />}
    </div>;
  }
  const lines = quotaLines(view, now);
  return <div className="accounts-usage">
    {lines.length ? lines.map((line, index) => <div key={line.id} className="accounts-quota-line">
      <QuotaBar window={view.windows[index]} now={now} />
      <span className="accounts-quota-mark">{line.skip === 'credits' ? <span className="accounts-chip">{t('크레딧')}</span>
        : line.skip === 'skipped' ? <span className="accounts-chip" data-tone="warn">{t('건너뜀')}</span> : null}</span>
    </div>) : <small>{t('한도 정보 없음')}</small>}
    {view.provider === 'agy' && view.quota?.observed_at && <small>
      {formatNodes(t('관측 {0}', '{0}'), <TimeTag at={view.quota.observed_at} now={now} />)}
    </small>}
    {issue && <Observation issue={issue} now={now} />}
  </div>;
}

function Observation({ issue, now }: { issue: { error: string; at?: string }; now: number }) {
  return <details className="accounts-observation">
    <summary>{issue.at ? formatNodes(t('마지막 확인 {0}', '{0}'), <TimeTag at={issue.at} now={now} />) : t('관측 없음')}</summary>
    <p>{issue.error}</p>
  </details>;
}

export function AccountDetail({ view }: { view: AccountView }) {
  return <div className="accounts-detail">
    {view.planText && <p>{view.planText}</p>}
    {view.subscriptionText && <p data-warning={view.subscriptionExpired || undefined}>{view.subscriptionText}</p>}
    {view.creditText && <p>{view.creditText}</p>}
  </div>;
}

function AccountMore({ action, creditsSupported, busy, loginPending, creditPending, creditsEnabled, onAction }: {
  action: LoginAction | null; creditsSupported: boolean; busy: boolean; loginPending: boolean; creditPending: boolean; creditsEnabled: boolean;
  onAction: (key: string) => void;
}) {
  if (!action && !creditsSupported) return null;
  return <span className="accounts-touch-actions"><Popover title={t('동작')}
    trigger={<IconButton label={t('동작')} icon="more" isDisabled={busy} />}>
    {action && <SmallLabelButton isBusy={loginPending} onPress={() => onAction('login')}>{action.label}</SmallLabelButton>}
    {creditsSupported && <div className="accounts-credit-option"><span>{t('한도 뒤 크레딧')}</span>
      <IconToggle label={t('한도 뒤 크레딧')} icon={creditsEnabled ? 'check' : 'square'} isSelected={creditsEnabled}
        isDisabled={creditPending} onChange={() => onAction('credits')} /></div>}
  </Popover></span>;
}

export function AccountActionsCell({ view, actions }: { view: AccountView; actions: AccountActions }) {
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const action = loginAction(view), credit = actions.creditState(view.key);
  const creditsSupported = !view.apiKey && view.provider !== 'agy';
  const pending = busy || action?.busy === true;
  const loginPending = pending || action?.kind === 'login' && actions.loginBusy;
  const run = async (work: () => Promise<void>) => {
    if (pending) return;
    setBusy(true); setError('');
    try { await work(); }
    catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { setBusy(false); }
  };
  const name = `${view.name} (${view.key})`;
  return <div className="accounts-actions">
    {action && <SmallLabelButton className="accounts-secondary-action" isBusy={loginPending} isDisabled={loginPending}
      onPress={() => { void run(() => action.kind === 'login' ? actions.login(view.provider, view.key) : actions.portal(view)); }}>
      {action.busy ? t('브라우저에서 로그인 중…') : action.label}
    </SmallLabelButton>}
    {creditsSupported && <SmallLabelButton className="accounts-secondary-action" aria-pressed={view.creditsEnabled} isBusy={credit.busy} isDisabled={pending || credit.busy}
      onPress={() => { void run(() => actions.credits(view, !view.creditsEnabled)); }}>{t('한도 뒤 크레딧')}</SmallLabelButton>}
    <ConfirmDialog trigger={<SmallLabelButton variant="danger" isDisabled={pending}>{t('연결 해제')}</SmallLabelButton>}
      title={t('연결 해제')} description={t('{0} 연결을 해제할까요? 다시 쓰려면 로그인해야 합니다.', name)}
      confirmLabel={t('해제')} onConfirm={() => actions.disconnect(view)} />
    <AccountMore action={action} creditsSupported={creditsSupported} busy={busy} loginPending={loginPending} creditPending={pending || credit.busy}
      creditsEnabled={view.creditsEnabled}
      onAction={key => {
        if (key === 'credits') void run(() => actions.credits(view, !view.creditsEnabled));
        else if (action) void run(() => action.kind === 'login' ? actions.login(view.provider, view.key) : actions.portal(view));
      }} />
    {error && <p className="accounts-error" role="alert">{error}</p>}
    {credit.error && <p className="accounts-error" role="alert">{credit.error}
      <SmallLabelButton onPress={credit.retry}>{t('다시 시도')}</SmallLabelButton></p>}
  </div>;
}
