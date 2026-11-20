import { useState } from 'react';
import { t } from '../../app/language';
import { useAddress } from '../../app/navigation';
import { useDataSelector } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableGroup, TableItem, TableRow } from '../../parts/table';
import { TablePreferences, TablePreferencesProvider, useTablePreferences } from '../../parts/table/preferences';
import '../usage/charts/usage-charts.css';
import { useHistoryClock } from '../history/query';
import type { SettingsSection } from '../settings/contract';
import { Section } from '../settings/fields';
import { AccountActionsCell, AccountDetail, AccountIdentity, AccountUsage } from './AccountCells';
import { AddAccountButton, CliProvider } from './AccountDialog';
import { CliAccountNotice, useCliAccounts } from './CliAccounts';
import { accountGroups, accountViews, applyOrder, detailSort, loginErrors, nameSort, providerChoices, usageSort } from './accountsModel';
import type { AccountView, ProviderInfo } from './accountsModel';
import { useAccountReorder, reorderKeys } from './useAccountReorder';
import { useAccounts } from './useAccounts';
import './accounts.css';

type Row = { view: AccountView; ordered: boolean; dragSource: boolean; dropTarget: boolean };

function ProviderState({ group }: { group: ReturnType<typeof accountGroups>[number] }) {
  if (group.cli) return <CliProvider status={group.cli.status === 'done' ? 'done' : 'pending'} note={group.cli.note} />;
  return group.error ? <span role="alert" className="accounts-error">{group.error.message}</span> : null;
}

const providerKeys = (views: readonly AccountView[], provider: string) =>
  views.filter(view => view.provider === provider).map(view => view.key);

export function AccountsSection() {
  const project = useAddress().project;
  const [scope, setScope] = useState(() => ({ project, preferences: new TablePreferences() }));
  if (scope.project !== project) setScope({ project, preferences: new TablePreferences() });
  return <TablePreferencesProvider preferences={scope.preferences}><AccountsContent /></TablePreferencesProvider>;
}

function AccountsContent() {
  const providers = useDataSelector(state => (state.sources[state.currentProject]?.providers ?? []) as readonly ProviderInfo[]);
  const visible = useDataSelector(state => state.visible);
  const cli = useCliAccounts(providers.find(provider => provider.id === 'agy' && provider.accounts));
  const now = useHistoryClock(visible);
  const { data, quotas, quotaError, quotaLoading, orders, portalLogins, credits, writes } = useAccounts();
  const views = accountViews(applyOrder(data.accounts ?? [], orders), quotas, credits, portalLogins, now);
  const columns: TableColumn<Row>[] = [
    { id: 'account', label: t('계정'), minWidth: 210, width: 240, rowHeader: true, kind: 'title',
      sortValue: row => nameSort(row.view), render: row => <AccountIdentity view={row.view} now={now} ordered={row.ordered}
        dragging={row.dragSource} dropTarget={row.dropTarget} /> },
    { id: 'usage', label: t('사용량'), minWidth: 430, sortValue: row => usageSort(row.view),
      render: row => <AccountUsage view={row.view} now={now} readError={quotaError} /> },
    { id: 'detail', label: t('상세'), minWidth: 140, width: 264, sortValue: row => detailSort(row.view),
      render: row => <AccountDetail view={row.view} /> },
    { id: 'accountActions', label: t('동작'), minWidth: 150, width: 150, kind: 'actions',
      sortValue: row => row.view.rank,
      render: row => <AccountActionsCell view={row.view} actions={{
        loginBusy: writes.login !== null, login: writes.connect, portal: writes.portal, credits: writes.credits, disconnect: writes.disconnect,
        creditState: writes.creditState,
      }} /> },
  ];
  const config = { columns, widthKey: 'accounts', room: 'usage', saved: ['account', 'detail', 'accountActions'] };
  const { order } = useTablePreferences(config), ordered = !order;
  const { root, drag, handlers } = useAccountReorder(ordered, (provider, from, to) => {
    const next = reorderKeys(providerKeys(views, provider), from, to);
    if (next) writes.reorder(provider, next);
  }, provider => providerKeys(views, provider));
  const groups = accountGroups(providers, views, loginErrors(data));
  const items: TableItem<Row>[] = groups.map(group => ({
    type: 'group', id: `provider:${group.provider.id}`, label: group.label, count: group.count,
    leading: group.cli ? undefined : <span className="accounts-dot" data-provider={group.provider.id} aria-hidden="true" />,
    actions: <><ProviderState group={group} />
      {group.provider.accounts && <SmallLabelButton icon="plus" isDisabled={cli.busy || cli.adding}
        isBusy={cli.busy && !cli.adding} onPress={() => { void cli.run('add'); }}>{t('추가')}</SmallLabelButton>}</>,
    rows: group.rows.map(view => ({
      id: `${view.provider}:${view.key}`, textValue: view.name, type: 'row',
      value: { view, ordered, dragSource: drag?.key === view.key, dropTarget: drag?.target === view.key },
    }) satisfies TableRow<Row>),
  } satisfies TableGroup<Row>));
  return <div ref={root} className="accounts-section" {...handlers}>
    <Section id="accounts-section" title={t('Provider 계정')}
      actions={<><SmallLabelButton icon="refresh" isBusy={writes.refreshBusy} onPress={writes.refresh}>{t('계정 정보 새로고침')}</SmallLabelButton>
        <AddAccountButton providers={providerChoices(providers)} connect={writes.connect} save={writes.saveKey} /></>}>
      {quotaError && <Callout kind="error">{t('조회 실패')} · {quotaError}
        <SmallLabelButton onPress={writes.retryQuotas}>{t('다시 시도')}</SmallLabelButton></Callout>}
      {quotaLoading && !quotas.length && <p role="status">{t('불러오는 중…')}</p>}
      {data.agy_refresh_error && <Callout kind="error">Antigravity CLI · {t('조회 실패')} · {data.agy_refresh_error}</Callout>}
      <CliAccountNotice flow={cli} />
      <DataTable {...config} label={t('Provider 계정')} items={items} emptyState={t('연결된 계정 없음')} />
      <p className="accounts-note" data-ordered={ordered || undefined}>{ordered
        ? t('드래그로 순서 변경 · Alt+위/아래') : t('기본 순서에서만 순서를 바꿀 수 있습니다')}</p>
    </Section>
  </div>;
}

export default { id: 'accounts', tab: 'accounts', order: 10, needsServerSettings: true, Component: AccountsSection } satisfies SettingsSection;
