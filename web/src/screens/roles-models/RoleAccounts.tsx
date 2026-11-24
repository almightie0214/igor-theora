import { createContext, useContext, useState } from 'react';
import type { ReactNode } from 'react';
import { useDataSelector, usePanelRevision } from '../../data';
import { t } from '../../app/language';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useRead } from '../workspace/useRead';
import { useRoleSettings } from './settings';

export type RoleAccount = { provider: string; connected?: boolean; state?: string; until?: string };
const AccountsContext = createContext<readonly RoleAccount[]>([]);
export const useRoleAccounts = () => useContext(AccountsContext);
export function RoleAccounts({ children }: { children: ReactNode }) {
  const settings = useRoleSettings(), project = useDataSelector(state => state.currentProject);
  const visible = useDataSelector(state => state.visible), revision = usePanelRevision(project, ['quotas', 'login']);
  const [retry, setRetry] = useState(0);
  const key = `role-accounts:${project}`;
  const read = useRead<readonly RoleAccount[]>([{ key, path: '/api/quotas', revision: JSON.stringify([revision, retry]) }], visible)[key];
  const accounts = read.data ?? settings.accounts ?? [];
  return <AccountsContext value={accounts}>
    {read.phase === 'refreshing' && <span role="status" aria-label={t('불러오는 중…')}><Icon name="spinner" className="control-spin" /></span>}
    {read.error && <Callout kind="error">{t('조회 실패')}: {read.error}<SmallLabelButton onPress={() => setRetry(retry + 1)}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {children}
  </AccountsContext>;
}
