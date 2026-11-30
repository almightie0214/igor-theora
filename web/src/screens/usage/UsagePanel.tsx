import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { ConsoleDataContext, useDataSelector } from '../../data';
import { quotaCredits, quotaWindowView } from './charts/time';
import { quotaObservation } from './quotaObservation';
import { useQuotaRefresh } from './useQuotaRefresh';
import { useUsageHome, useUsageRead } from './useUsageRead';
import type { UsageProviderInfo, UsageQuota } from './charts';
import './charts/usage-charts.css';
import './usage.css';

export type QuotaAccount = UsageQuota & {
  key: string; rank: number; name?: string; connected: boolean; tracked?: boolean;
  state?: string; reason?: string; until?: string;
};

/** One provider row of the side menu: the active account, or the first one. */
export type ProviderLine = {
  provider: string;
  name: string;
  label: string;
  value: string;
  /** The tightest window's use; absent when the account has no limit window. */
  percent?: number;
  issue?: string;
};

export type UsageMenuState = {
  engine?: string;
  lines: readonly ProviderLine[];
  known: boolean;
  refreshPending: boolean;
  error?: string;
  readBusy: boolean;
  retryRead: () => void;
};

class SummaryStore {
  private value = '';
  private snapshot: UsageMenuState | null = null;
  private openSurfaces = new Set<symbol>();
  private listeners = new Set<() => void>();
  private stateListeners = new Set<() => void>();
  private openListeners = new Set<() => void>();
  getSnapshot = () => this.value;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  getState = () => this.snapshot;
  subscribeState = (listener: () => void) => {
    this.stateListeners.add(listener);
    return () => { this.stateListeners.delete(listener); };
  };
  isAnyOpen = () => this.openSurfaces.size > 0;
  subscribeOpen = (listener: () => void) => {
    this.openListeners.add(listener);
    return () => { this.openListeners.delete(listener); };
  };
  set(next: string) {
    if (next === this.value) return;
    this.value = next;
    this.listeners.forEach(listener => listener());
  }
  setState(next: UsageMenuState) {
    this.snapshot = next;
    this.stateListeners.forEach(listener => listener());
  }
  setSurfaceOpen(id: symbol, open: boolean) {
    const before = this.openSurfaces.size > 0;
    if (open) this.openSurfaces.add(id);
    else this.openSurfaces.delete(id);
    if ((this.openSurfaces.size > 0) !== before) {
      this.openListeners.forEach(listener => listener());
    }
  }
}

const emptySummary = new SummaryStore();
const SummaryContext = createContext<SummaryStore>(emptySummary);

export function useUsageSummary() {
  const summaryStore = useContext(SummaryContext);
  return useSyncExternalStore(summaryStore.subscribe, summaryStore.getSnapshot, summaryStore.getSnapshot);
}

/** Usage rows for the side menu. While `open`, the quota refresh rule runs as it did for the old panel. */
export function useUsageMenu(open: boolean) {
  const summaryStore = useContext(SummaryContext);
  const [surfaceId] = useState(() => Symbol('usage-menu'));
  useEffect(() => {
    summaryStore.setSurfaceOpen(surfaceId, open);
    return () => summaryStore.setSurfaceOpen(surfaceId, false);
  }, [summaryStore, surfaceId, open]);
  return useSyncExternalStore(summaryStore.subscribeState, summaryStore.getState, summaryStore.getState);
}

export function UsagePanelProvider({ children }: { children: ReactNode }) {
  const store = useContext(ConsoleDataContext);
  const [summaryStore] = useState(() => new SummaryStore());
  return (
    <SummaryContext value={summaryStore}>
      {children}
      {store && <UsageQuotaOwner summaryStore={summaryStore} />}
    </SummaryContext>
  );
}

export function providerLines(rows: readonly QuotaAccount[], providers: readonly UsageProviderInfo[], now: number): ProviderLine[] {
  const ranked = [...rows].sort((a, b) => a.rank - b.rank);
  return [...new Set(ranked.map(row => row.provider))].map(provider => {
    const own = ranked.filter(row => row.provider === provider);
    const row = own.find(item => item.state === 'active') ?? own[0];
    const name = providers.find(item => item.id === provider)?.name || provider;
    const top = [...(row.windows ?? [])].sort((a, b) => b.used_percent - a.used_percent)[0];
    const observation = quotaObservation(row);
    const issue = observation ? `${t('조회 실패')} · ${observation.error}` : undefined;
    if (top) {
      const view = quotaWindowView(top, now);
      return { provider, name, label: `${name} · ${view.label}`, value: `${view.roundedPercent} · ${view.resetRelative}`, percent: top.used_percent, issue };
    }
    const credits = row.credits == null ? '' : String(row.credits).trim();
    if (credits) return { provider, name, label: `${name} · ${t('잔액')}`, value: quotaCredits(credits), issue };
    return { provider, name, label: name, value: t('한도 정보 없음'), issue };
  });
}

/** Closed-row text: the provider with the tightest limit, then read state. */
export function usageSummary(lines: readonly ProviderLine[], status: { known: boolean; busy: boolean; error?: string }) {
  const tightest = lines.filter(line => line.percent !== undefined).sort((a, b) => b.percent! - a.percent!)[0];
  return [
    status.known && tightest ? `${tightest.name} ${Math.round(tightest.percent!)}%` : '',
    status.error || lines.some(line => line.issue) ? t('조회 실패') : '',
    status.busy ? t('조회 중') : '',
  ].filter(Boolean).join(' · ');
}

function useQuotaRevision(): string {
  return useDataSelector(state => JSON.stringify([
    state.currentBase,
    ...Object.entries(state.signals)
      .filter(([, signal]) => (signal.tables.quotas ?? 0) > 0 || (signal.tables.login ?? 0) > 0)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([id, signal]) => [id, signal.tables.quotas ?? 0, signal.tables.login ?? 0]),
  ]));
}
function useQuotaState(panelVisible: boolean, summaryStore: SummaryStore, now: number) {
  const documentVisible = useDataSelector(state => state.visible);
  const currentProject = useDataSelector(state => state.currentProject);
  const { engine, providers } = useUsageHome();
  const readVisible = documentVisible && Boolean(currentProject);
  const revision = useQuotaRevision(), [retry, setRetry] = useState(0);
  const read = useUsageRead<readonly QuotaAccount[]>('/api/quotas', revision + ':' + retry, readVisible);
  const data = Array.isArray(read.data) ? read.data : undefined;
  const lines = useMemo(() => providerLines((data ?? []).filter(row => row.connected), providers, now), [data, providers, now]);
  const refresh = useQuotaRefresh(data, panelVisible, engine);
  const status = { known: data !== undefined, busy: readVisible && (read.busy || (panelVisible && refresh.pending)), error: read.error || refresh.error };
  const summary = readVisible || data !== undefined || status.error ? usageSummary(lines, status) : '';
  useEffect(() => { summaryStore.set(summary); }, [summary, summaryStore]);
  const retryRead = useCallback(() => { if (read.error) setRetry(value => value + 1); else refresh.retry(); }, [read.error, refresh]);
  return { engine, data, lines, refresh, read, status, retryRead };
}
function UsageQuotaOwner({ summaryStore }: { summaryStore: SummaryStore }) {
  const documentVisible = useDataSelector(state => state.visible);
  const panelOpen = useSyncExternalStore(summaryStore.subscribeOpen, summaryStore.isAnyOpen, summaryStore.isAnyOpen);
  const panelVisible = panelOpen && documentVisible;
  const [now, setNow] = useState(Date.now);
  const { engine, data, lines, refresh, read, status, retryRead } = useQuotaState(panelVisible, summaryStore, now);
  useEffect(() => {
    if (!panelVisible) return;
    const timer = setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(timer);
  }, [panelVisible]);
  useLayoutEffect(() => {
    summaryStore.setState({
      engine, lines, known: data !== undefined,
      refreshPending: refresh.pending, error: status.error, readBusy: read.busy, retryRead,
    });
  }, [summaryStore, engine, lines, data, refresh.pending, status.error, read.busy, retryRead]);
  return null;
}
