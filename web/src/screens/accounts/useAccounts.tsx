import { useEffect, useMemo, useRef, useState } from 'react';
import { useDataSelector, usePanelRevision } from '../../data';
import { useToasts } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { message } from '../settings/SettingsController';
import { useRead } from '../workspace/useRead';
import { keyPayload } from './accountsModel';
import type { AccountView, AccountsData, QuotaRow } from './accountsModel';
import { useAccountLogins } from './useAccountLogins';
import { useAccountOrder } from './useAccountOrder';

/** Account commands write once; server login/quotas signals own synchronization. */
export function useAccounts() {
  const toasts = useToasts(), { controller, snapshot } = useSettings(), api = controller.api;
  const data = useMemo(() => (snapshot.data ?? {}) as AccountsData, [snapshot.data]);
  const project = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, ['quotas', 'login']);
  const [retry, setRetry] = useState(0);
  const key = `accounts-quotas:${project}`;
  const read = useRead<readonly QuotaRow[]>([{ key, path: '/api/quotas',
    revision: JSON.stringify([revision, retry]) }], visible)[key];
  const { orders, reorder } = useAccountOrder(controller, data.accounts ?? emptyAccounts, toasts);
  const logins = useAccountLogins(controller, data, toasts);
  const refreshScope = visible ? project : '';
  const refreshing = useRef(false), refreshSerial = useRef(0);
  const [busyScope, setBusyScope] = useState<string | null>(null);
  useEffect(() => {
    refreshSerial.current++;
    refreshing.current = false;
  }, [refreshScope]);
  useEffect(() => () => { refreshSerial.current++; }, []);
  const refreshBusy = visible && busyScope === refreshScope;
  const refresh = async () => {
    if (!visible || refreshing.current) return;
    const serial = ++refreshSerial.current, scope = refreshScope;
    refreshing.current = true; setBusyScope(scope);
    try {
      const results = await Promise.allSettled([api.post('/quota/refresh', {}), controller.refresh(true, true)]);
      if (serial !== refreshSerial.current) return;
      const failed = results.find(result => result.status === 'rejected');
      if (failed?.status === 'rejected') throw failed.reason;
      const settingsError = controller.getSnapshot().error;
      if (settingsError) throw new Error(settingsError);
      toasts.closeKey('account-refresh');
    } catch (failure) {
      if (serial !== refreshSerial.current) return;
      toasts.show({ title: message(failure), key: 'account-refresh', kind: 'error' });
    } finally {
      if (serial === refreshSerial.current) { refreshing.current = false; setBusyScope(null); }
    }
  };
  const credits = async (view: AccountView, allow: boolean) => {
    controller.schedule(`account-credit:${view.key}`, {
      path: '/provider/credits', payload: { account: view.key, allow }, revertOnError: true,
      apply: (saved, payload) => ({ ...saved,
        credits: { ...(saved.credits as Record<string, boolean>), [view.key]: payload.allow === true } }),
    });
  };
  const creditState = (key: string) => {
    const entry = snapshot.saves.get(`account-credit:${key}`);
    return { error: entry?.error ?? '', busy: entry?.phase === 'pending' || entry?.phase === 'saving',
      retry: () => controller.retry(`account-credit:${key}`) };
  };
  return {
    data, quotas: read.data ?? [], quotaError: read.error ?? '',
    quotaLoading: read.phase === 'loading' || read.phase === 'refreshing', orders,
    portalLogins: logins.portalLogins, credits: data.credits ?? {},
    writes: {
      ...logins, credits, creditState,
      saveKey: async (provider: string, key: string, workspace: string) => {
        await controller.track(api.post('/provider/key', keyPayload(provider, key, workspace)));
      },
      disconnect: async (view: AccountView) => {
        await controller.track(api.post('/provider/disconnect', { provider: view.provider, account: view.key }));
      },
      reorder,
      refresh: () => { void refresh(); }, refreshBusy,
      retryQuotas: () => setRetry(value => value + 1),
    },
  };
}
const emptyAccounts: NonNullable<AccountsData['accounts']> = [];
