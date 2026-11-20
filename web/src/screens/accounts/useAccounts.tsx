import { useMemo, useRef, useState } from 'react';
import { useDataSelector, usePanelRevision } from '../../data';
import { useToasts } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { message } from '../settings/SettingsController';
import { useRead } from '../workspace/useRead';
import { keyPayload } from './accountsModel';
import type { AccountView, AccountsData, QuotaRow } from './accountsModel';
import { useAccountLogins } from './useAccountLogins';

/** Account commands write once; server login/quotas signals own synchronization. */
export function useAccounts() {
  const toasts = useToasts(), { controller, snapshot } = useSettings(), api = controller.api;
  const data = useMemo(() => (snapshot.data ?? {}) as AccountsData, [snapshot.data]);
  const project = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, ['quotas', 'login']);
  const [retry, setRetry] = useState(0);
  const read = useRead<readonly QuotaRow[]>([{ key: 'accounts-quotas', path: '/api/quotas',
    revision: JSON.stringify([project, revision, retry]) }], visible)['accounts-quotas'];
  const [orders, setOrders] = useState<Readonly<Record<string, readonly string[]>>>({});
  const queue = useRef(new Map<string, readonly string[]>()), passing = useRef(false);
  const logins = useAccountLogins(controller, data, toasts);
  const refreshing = useRef(false), [refreshBusy, setRefreshBusy] = useState(false);
  const refresh = async () => {
    if (!visible || refreshing.current) return;
    refreshing.current = true; setRefreshBusy(true);
    try {
      const results = await controller.track(Promise.allSettled([api.post('/quota/refresh', {}), controller.refresh(true, true)]));
      const failed = results.find(result => result.status === 'rejected');
      if (failed?.status === 'rejected') throw failed.reason;
    } catch (failure) { toasts.show({ title: message(failure), key: 'account-refresh', kind: 'error' }); }
    finally { refreshing.current = false; setRefreshBusy(false); }
  };
  const [seen, setSeen] = useState(data);
  if (seen !== data) {
    setSeen(data);
    const entries = Object.entries(orders).filter(([provider, keys]) => savedKeys(data, provider).join() !== keys.join());
    if (entries.length !== Object.keys(orders).length) setOrders(Object.fromEntries(entries));
  }
  const flushOrders = async () => {
    if (passing.current) return;
    passing.current = true;
    try {
      while (queue.current.size) {
        const [provider, keys] = queue.current.entries().next().value!;
        queue.current.delete(provider);
        await controller.track(api.post('/provider/order', { provider, accounts: keys }));
      }
    } catch (failure) {
      queue.current.clear(); setOrders({}); toasts.show({ title: message(failure), key: 'provider-order', kind: 'error' });
    } finally { passing.current = false; }
  };
  const credits = async (view: AccountView, allow: boolean) => {
    controller.schedule(`account-credit:${view.key}`, {
      path: '/provider/credits', payload: { account: view.key, allow },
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
      reorder: (provider: string, keys: readonly string[]) => {
        setOrders(current => ({ ...current, [provider]: keys })); queue.current.set(provider, keys); void flushOrders();
      },
      refresh: () => { void refresh(); }, refreshBusy,
      retryQuotas: () => setRetry(value => value + 1),
    },
  };
}
const savedKeys = (data: AccountsData, provider: string) =>
  (data.accounts ?? []).filter(account => account.provider === provider).map(account => account.key);
