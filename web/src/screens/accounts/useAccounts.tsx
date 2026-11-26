import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { useDataSelector, usePanelRevision } from '../../data';
import { useToasts } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { message } from '../settings/SettingsController';
import { useRead } from '../workspace/useRead';
import { keyPayload } from './accountsModel';
import type { AccountView, AccountsData, QuotaRow } from './accountsModel';
import { useAccountLogins } from './useAccountLogins';
import { useAccountOrder } from './useAccountOrder';

type RefreshRound = { generation: number };

/** Single owner of manual refresh occupancy and stale-round invalidation across visibility/scope/Activity transitions. */
class AccountRefresh {
  private generation = 0;
  private active: RefreshRound | null = null;
  private listeners = new Set<() => void>();
  getSnapshot = () => this.active !== null && this.active.generation === this.generation;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  invalidate() {
    this.generation++;
    if (!this.active) return;
    this.active = null;
    this.notify();
  }
  start(): RefreshRound | null {
    if (this.active && this.active.generation === this.generation) return null;
    const round = { generation: this.generation };
    this.active = round;
    this.notify();
    return round;
  }
  current(round: RefreshRound) {
    return this.active === round && this.generation === round.generation;
  }
  finish(round: RefreshRound) {
    if (this.active !== round) return;
    this.active = null;
    this.notify();
  }
  private notify() { this.listeners.forEach(listener => listener()); }
}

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
  const [refresher] = useState(() => new AccountRefresh());
  useEffect(() => {
    if (!visible) refresher.invalidate();
    return () => refresher.invalidate();
  }, [refresher, visible, project]);
  const refreshBusy = useSyncExternalStore(refresher.subscribe, refresher.getSnapshot, refresher.getSnapshot);
  const refresh = async () => {
    if (!visible) return;
    const round = refresher.start();
    if (!round) return;
    try {
      const results = await Promise.allSettled([api.post('/quota/refresh', {}), controller.refresh(true, true)]);
      if (!refresher.current(round)) return;
      const failed = results.find(result => result.status === 'rejected');
      if (failed?.status === 'rejected') throw failed.reason;
      const settingsError = controller.getSnapshot().error;
      if (settingsError) throw new Error(settingsError);
      toasts.closeKey('account-refresh');
    } catch (failure) {
      if (!refresher.current(round)) return;
      toasts.show({ title: message(failure), key: 'account-refresh', kind: 'error' });
    } finally {
      refresher.finish(round);
    }
  };
  const credits = async (view: AccountView, allow: boolean) => {
    const id = `account-credit:${view.key}`;
    const savedAllow = Boolean((controller.savedData() as AccountsData | null)?.credits?.[view.key]);
    if (!controller.isSending(id) && allow === savedAllow && controller.isProjected(id)) {
      controller.cancelPending(id);
      return;
    }
    controller.schedule(id, {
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
