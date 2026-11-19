import { useState } from 'react';
import { t } from '../../app/language';
import { Button, SmallLabelButton } from '../../parts/controls';
import { formatNodes, QuotaBar, TimeTag } from './charts/UsageReads';
import { quotaObservation } from './quotaObservation';
import { dateAt, quotaCredits, quotaName } from './charts/time';
import type { UsageProviderInfo, UsageQuota } from './charts';

export type QuotaAccount = UsageQuota & {
  key: string; rank: number; name?: string; connected: boolean; tracked?: boolean;
  state?: string; reason?: string; until?: string;
};
function AccountIssue({ row, now }: { row: QuotaAccount; now: number }) {
  const [expanded, setExpanded] = useState(false);
  if (row.state !== 'rejected' && row.state !== 'exhausted') return null;
  const rejected = row.state === 'rejected';
  const label = rejected ? t('거부됨') : row.reason?.startsWith('credit:') ? t('크레딧 소진') : t('한도 소진');
  const detail = rejected || !!dateAt(row.until);
  return <>{detail ? <SmallLabelButton aria-expanded={expanded} onPress={() => setExpanded(!expanded)}>{label}</SmallLabelButton> : <span>{label}</span>}
    {expanded && <div>{rejected ? <>{t('다시 로그인 필요')} {quotaName(row.reason)}</> : formatNodes(t('{0}까지', '{0}'), <TimeTag at={row.until!} now={now} />)}</div>}</>;
}
function ObservationIssue({ row, error, now }: { row: QuotaAccount; error?: string; now: number }) {
  const observation = quotaObservation(row, error);
  if (!observation) return null;
  return <details><summary>{observation.at ? formatNodes(t('마지막 확인 {0}', '{0}'), <TimeTag at={observation.at} now={now} />) : t('관측 없음')}</summary>
    <p>{observation.error}</p></details>;
}
export function QuotaAccounts({ rows, choice, choose, now, providers, error }: {
  rows: readonly QuotaAccount[]; choice?: string; choose: (key: string) => void; now: number; providers: readonly UsageProviderInfo[]; error?: string;
}) {
  return <>{[...new Set(rows.map(row => row.provider))].map(provider => <section key={provider} className="usage-panel-provider"><h3>{providers.find(row => row.id === provider)?.name || provider}</h3>
    {rows.filter(row => row.provider === provider).sort((a, b) => a.rank - b.rank).map(row => <div key={row.key} className="usage-panel-account" data-selected={row.key === choice}>
      <Button aria-pressed={row.key === choice} onPress={() => choose(row.key)}>{row.rank}. {quotaName(row.name, row.key) || t('계정 {0}', row.rank)}</Button>
      <AccountIssue row={row} now={now} />
      {row.kind === 'api_key' ? <p>{row.credits != null && String(row.credits).trim() ? t('잔액 {0}', quotaCredits(row.credits)) : t('API 크레딧')}</p>
        : <><small>{quotaName(row.plan) || t('플랜 —')}{row.provider === 'codex' && ` · credits ${quotaCredits(row.credits)}`}</small>
          {row.windows?.length ? row.windows.map(window => <QuotaBar key={window.label} window={window} now={now} />) : <p>{t('한도 정보 없음')}</p>}</>}
      <ObservationIssue row={row} error={error} now={now} />
    </div>)}
  </section>)}</>;
}
