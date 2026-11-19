import { createContext, useContext, useEffect, useId, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { Dialog, Heading } from 'react-aria-components';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import { Button, IconButton, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { quotaCredits, quotaName, stamp } from './charts/time';
import { quotaObservation } from './quotaObservation';
import { useQuotaRefresh } from './useQuotaRefresh';
import { QuotaAccounts, type QuotaAccount } from './QuotaAccounts';
import { useUsageHome, useUsageRead, useUsageRevision } from './useUsageRead';
import type { JudgeUsage, UsageProviderInfo } from './charts';
import './charts/usage-charts.css';
import './usage.css';

const PanelContext = createContext<((anchor: HTMLButtonElement, menu?: boolean) => void) | null>(null);
const SummaryContext = createContext('');
export function useUsagePanel() { return useContext(PanelContext); }
export function UsagePanelProvider({ children }: { children: ReactNode }) {
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null), [visited, setVisited] = useState(false);
  const [summary, setSummary] = useState('');
  const frame = useRef(0), trigger = useRef<HTMLButtonElement | null>(null);
  useEffect(() => () => cancelAnimationFrame(frame.current), []);
  const open = (button: HTMLButtonElement, menu = false) => {
    const show = () => { trigger.current = button; setVisited(true); setAnchor(button); };
    // Let the menu's FocusScope close before mounting the dialog FocusScope.
    if (menu) frame.current = requestAnimationFrame(show); else show();
  };
  return <PanelContext value={open}><SummaryContext value={summary}>{children}</SummaryContext>
    {visited && <QuotaPanel anchor={anchor} trigger={trigger} close={() => setAnchor(null)} onSummary={setSummary} />}
  </PanelContext>;
}
export function UsagePanelTrigger({ compact = false }: { compact?: boolean }) {
  const open = useUsagePanel(), summary = useContext(SummaryContext), ref = useRef<HTMLButtonElement>(null), summaryId = useId();
  return <><Button ref={ref} className="usage-panel-trigger" aria-label={t('사용현황')} icon="chart" aria-haspopup="dialog" aria-describedby={summary ? summaryId : undefined}
    onPress={() => { if (ref.current) open?.(ref.current); }}><span title={summary || undefined}>{compact ? '' : summary || t('사용현황')}</span></Button>
    {summary && <span id={summaryId} className="usage-visually-hidden">{summary}</span>}</>;
}
function chosenAccount(rows: readonly QuotaAccount[], choice: string) {
  return rows.find(row => row.key === choice) || rows.find(row => row.provider === choice && row.state === 'active') || rows.find(row => row.provider === choice) || rows[0];
}
function accountSummary(chosen: QuotaAccount | undefined, providers: readonly UsageProviderInfo[]) {
  if (!chosen) return t('연결된 계정 없음');
  const top = [...(chosen.windows ?? [])].sort((a, b) => b.used_percent - a.used_percent)[0];
  const value = top ? `${Math.round(top.used_percent)}% · ${top.label_text || top.label}` : chosen.kind === 'api_key' ? quotaCredits(chosen.credits) : t('한도 정보 없음');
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
  return <section><h3>Jev · {t(judge.status)}</h3><p>{t('PC 전체 · 이번 달 (UTC) {0} (추정)', judge.pc_month_cost ?? t('미확인'))}
    {judge.cap && ` / ${judge.cap} · ${judge.percent ?? t('미확인')}%`}</p>
    {judge.url && <a href={judge.url} target="_blank" rel="noopener noreferrer">{t('TypeSafe 콘솔')}</a>}</section>;
}
function PanelStatus({ stopped, pending, error, loading, empty, retry }: {
  stopped: boolean; pending: boolean; error?: string; loading: boolean; empty: boolean; retry: () => void;
}) {
  return <>{stopped ? <p role="status">{t('엔진 정지')}</p> : pending ? <p role="status">{t('조회 중…')}</p> : null}
    {error && <p role="alert">{error}<SmallLabelButton onPress={retry}>{t('다시 시도')}</SmallLabelButton></p>}
    {loading && <p role="status">{t('불러오는 중…')}</p>}
    {empty && <p>{t('연결된 계정 없음')} · <a href="/settings/accounts">{t('계정 연결 설정')}</a></p>}</>;
}
const quotaTables = ['quotas', 'login'];
function QuotaPanel({ anchor, trigger, close, onSummary }: {
  anchor: HTMLButtonElement | null; trigger: RefObject<HTMLButtonElement | null>; close: () => void; onSummary: (value: string) => void;
}) {
  const documentVisible = useDataSelector(state => state.visible), { engine, judge, providers } = useUsageHome();
  const visible = !!anchor && documentVisible;
  const revision = useUsageRevision(quotaTables), [retry, setRetry] = useState(0), [now, setNow] = useState(Date.now);
  const read = useUsageRead<readonly QuotaAccount[]>('/api/quotas', revision + ':' + retry, visible);
  const [choice, setChoice] = useState(() => { try { return localStorage.getItem('quota') || ''; } catch { return ''; } });
  const rows = (read.data ?? []).filter(row => row.connected), chosen = chosenAccount(rows, choice);
  const refresh = useQuotaRefresh(read.data, visible, engine);
  const status = { known: read.data !== undefined, busy: visible && (read.busy || refresh.pending), error: read.error || refresh.error };
  const summary = panelSummary(chosen, providers, status);
  useEffect(() => { onSummary(summary); }, [summary, onSummary]);
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(timer);
  }, [visible]);
  const expandedSide = !!anchor?.closest('.console-shell[data-compact=false] .shell-sidebar');
  const foldedNav = !!anchor?.closest('[data-shell-folded-nav]');
  const choose = (key: string) => { setChoice(key); try { localStorage.setItem('quota', key); } catch { /* Page selection remains usable. */ } };
  return <SurfacePopover isOpen={!!anchor} onOpenChange={value => { if (!value) close(); }} triggerRef={trigger}
    placement="top start" className="usage-panel" data-expanded-side={expandedSide} data-shell-folded-nav={foldedNav || undefined}>
    <Dialog aria-label={t('사용현황')} className="surface-popover-dialog"><div className="usage-panel-head"><Heading slot="title">{t('사용현황')}</Heading>
      <IconButton icon="x" label={t('닫기')} onPress={close} /></div>
      <PanelStatus stopped={engine === 'stopped'} pending={refresh.pending} error={status.error}
        loading={!read.data && read.busy} empty={!!read.data && !rows.length} retry={() => { if (read.error) setRetry(value => value + 1); else refresh.retry(); }} />
      <QuotaAccounts rows={rows} choice={chosen?.key} choose={choose} now={now} providers={providers} error={status.error} />
      <JudgeLine judge={judge} /><a href="/usage">{t('사용량')}</a>
    </Dialog>
  </SurfacePopover>;
}
