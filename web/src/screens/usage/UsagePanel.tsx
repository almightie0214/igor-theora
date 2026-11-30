import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { ConsoleDataContext, useDataSelector } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { judgeBudget } from './charts/JudgeUsageSection';
import { keyCredits, quotaName, stamp } from './charts/time';
import { quotaObservation } from './quotaObservation';
import { useQuotaRefresh } from './useQuotaRefresh';
import { QuotaAccounts, type QuotaAccount } from './QuotaAccounts';
import { useUsageHome, useUsageRead } from './useUsageRead';
import type { JudgeUsage, UsageProviderInfo } from './charts';
import './charts/usage-charts.css';
import './usage.css';

type UsagePanelSnapshot = {
  engine?: string;
  judge?: JudgeUsage;
  providers: readonly UsageProviderInfo[];
  data?: readonly QuotaAccount[];
  rows: readonly QuotaAccount[];
  chosen?: QuotaAccount;
  refreshPending: boolean;
  error?: string;
  readBusy: boolean;
  now: number;
  choose: (key: string) => void;
  retryRead: () => void;
};

class SummaryStore {
  private value = '';
  private snapshot: UsagePanelSnapshot | null = null;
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
  setState(next: UsagePanelSnapshot) {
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

export function UsagePanelBody({ active }: { active: boolean }) {
  const summaryStore = useContext(SummaryContext);
  const [surfaceId] = useState(() => Symbol('usage-panel-body'));
  useEffect(() => {
    summaryStore.setSurfaceOpen(surfaceId, active);
    return () => summaryStore.setSurfaceOpen(surfaceId, false);
  }, [summaryStore, surfaceId, active]);
  const state = useSyncExternalStore(summaryStore.subscribeState, summaryStore.getState, summaryStore.getState);
  if (!state) return null;
  return (
    <div className="usage-panel-body">
      <PanelStatus stopped={state.engine === 'stopped'} pending={state.refreshPending} error={state.error}
        loading={!state.data && state.readBusy} empty={!!state.data && !state.rows.length} retry={state.retryRead} />
      <QuotaAccounts rows={state.rows} choice={state.chosen?.key} choose={state.choose} now={state.now} providers={state.providers} error={state.error} />
      <JudgeLine judge={state.judge} />
    </div>
  );
}

function chosenAccount(rows: readonly QuotaAccount[], choice: string) {
  return rows.find(row => row.key === choice) || rows.find(row => row.provider === choice && row.state === 'active') || rows.find(row => row.provider === choice) || rows[0];
}
function accountSummary(chosen: QuotaAccount | undefined, providers: readonly UsageProviderInfo[]) {
  if (!chosen) return t('연결된 계정 없음');
  const top = [...(chosen.windows ?? [])].sort((a, b) => b.used_percent - a.used_percent)[0];
  const value = top ? `${Math.round(top.used_percent)}% · ${top.label_text || top.label}` : chosen.kind === 'api_key' ? keyCredits(chosen.credits) : t('한도 정보 없음');
  return `${providers.find(provider => provider.id === chosen.provider)?.name || chosen.provider} · ${quotaName(chosen.name, chosen.key) || t('계정 {0}', chosen.rank)} · ${value}`;
}
function panelSummary(chosen: QuotaAccount | undefined, providers: readonly UsageProviderInfo[], status: { known: boolean; busy: boolean; error?: string }) {
  if (!status.known && !status.error) return status.busy ? t('조회 중') : t('미확인');
  const value = status.known ? accountSummary(chosen, providers) : t('미확인');
  const observation = quotaObservation(chosen, status.error);
  const issue = observation ? `${t('조회 실패')} · ${observation.at ? t('마지막 확인 {0}', stamp(observation.at)) : t('관측 없음')} · ${observation.error}` : '';
  return [value, issue, status.busy ? t('조회 중…') : ''].filter(Boolean).join(' · ');
}
function JudgeLine({ judge }: { judge?: JudgeUsage }) {
  if (!judge) return null;
  const url = /^https?:\/\//i.test(judge.url ?? '') ? judge.url : '';
  return <section><h3>Jev · {t(judge.status)}</h3><p>{judgeBudget(judge)}</p>
    {url && <a href={url} target="_blank" rel="noopener noreferrer">{t('TypeSafe 콘솔')}</a>}</section>;
}
function PanelStatus({ stopped, pending, error, loading, empty, retry }: {
  stopped: boolean; pending: boolean; error?: string; loading: boolean; empty: boolean; retry: () => void;
}) {
  return <>{stopped ? <p role="status">{t('엔진 정지')}</p> : pending ? <p role="status">{t('조회 중…')}</p> : null}
    {error && <p role="alert">{error}<SmallLabelButton onPress={retry}>{t('다시 시도')}</SmallLabelButton></p>}
    {loading && <p role="status">{t('불러오는 중…')}</p>}
    {empty && <p>{t('연결된 계정 없음')} · <a href="/settings/accounts">{t('계정 연결 설정')}</a></p>}</>;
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
function useQuotaState(panelVisible: boolean, summaryStore: SummaryStore) {
  const documentVisible = useDataSelector(state => state.visible);
  const currentProject = useDataSelector(state => state.currentProject);
  const { engine, judge, providers } = useUsageHome();
  const readVisible = documentVisible && Boolean(currentProject);
  const revision = useQuotaRevision(), [retry, setRetry] = useState(0);
  const read = useUsageRead<readonly QuotaAccount[]>('/api/quotas', revision + ':' + retry, readVisible);
  const [choice, setChoice] = useState(() => { try { return localStorage.getItem('quota') || ''; } catch { return ''; } });
  const data = Array.isArray(read.data) ? read.data : undefined;
  const rows = (data ?? []).filter(row => row.connected), chosen = chosenAccount(rows, choice);
  const refresh = useQuotaRefresh(data, panelVisible, engine);
  const status = { known: data !== undefined, busy: readVisible && (read.busy || (panelVisible && refresh.pending)), error: read.error || refresh.error };
  const summary = readVisible || data !== undefined || status.error ? panelSummary(chosen, providers, status) : '';
  useEffect(() => { summaryStore.set(summary); }, [summary, summaryStore]);
  const choose = useCallback((key: string) => { setChoice(key); try { localStorage.setItem('quota', key); } catch { /* Page selection remains usable. */ } }, []);
  const retryRead = useCallback(() => { if (read.error) setRetry(value => value + 1); else refresh.retry(); }, [read.error, refresh]);
  return { engine, judge, providers, data, rows, chosen, refresh, read, status, choose, retryRead };
}
function UsageQuotaOwner({ summaryStore }: { summaryStore: SummaryStore }) {
  const documentVisible = useDataSelector(state => state.visible);
  const panelOpen = useSyncExternalStore(summaryStore.subscribeOpen, summaryStore.isAnyOpen, summaryStore.isAnyOpen);
  const panelVisible = panelOpen && documentVisible;
  const [now, setNow] = useState(Date.now);
  const { engine, judge, providers, data, rows, chosen, refresh, read, status, choose, retryRead } = useQuotaState(panelVisible, summaryStore);
  useEffect(() => {
    if (!panelVisible) return;
    const timer = setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(timer);
  }, [panelVisible]);
  useLayoutEffect(() => {
    summaryStore.setState({
      engine, judge, providers, data, rows, chosen,
      refreshPending: refresh.pending, error: status.error, readBusy: read.busy,
      now, choose, retryRead,
    });
  }, [summaryStore, engine, judge, providers, data, rows, chosen, refresh.pending, status.error, read.busy, now, choose, retryRead]);
  return null;
}
