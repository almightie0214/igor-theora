import { useEffect, useMemo, useRef, useState } from 'react';
import type { ScreenProps } from '../../app/route';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { useDataSelector } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { goalLabel, mergeProjectPrefixes } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { QuotaRefresh } from '../settings/SettingsProvider';
import { SmallLabelButton } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import { UsageResults } from './UsageResults';
import type { UsageAnalysisData, UsageRateMetric } from './charts';
import { usageDimensions } from './charts/format';
import { Facets, FilterChips, GroupingControls, PeriodForm } from './UsageControls';
import { UsagePlaceContext, useUsagePlace } from './place';
import { apiQuery, initialQuery, narrowQuery, periodQuery, readSelection, restorePeriod, setValues } from './query';
import { useUsageHome, useUsageRead, useUsageRevision } from './useUsageRead';
import type { UsageRead } from './useUsageRead';
import './usage.css';

const tables = ['usage', 'runs', 'goals', 'tasks', 'quotas', 'quota_observations', 'login', 'projects'];
export function withNames(data: UsageAnalysisData, projects: readonly ProjectPrefix[] = []): UsageAnalysisData {
  const sources = mergeProjectPrefixes(data.sources, projects);
  const byId = new Map(sources.map(source => [source.id, source]));
  const names = new Map<string, string>();
  for (const [key, goal] of Object.entries(data.goals ?? {})) {
    const [projectId, goalId = ''] = key.split('/');
    const projectName = byId.get(projectId)?.name || projectId;
    if (goal.reserved) {
      names.set(JSON.stringify(['goal', key]), `${projectName} · ${goal.title}`);
      continue;
    }
    const label = goalLabel({ project: projectId, id: goalId, seq: goal.seq }, sources);
    names.set(JSON.stringify(['goal', key]), `${projectName} · ${[label, goal.title].filter(Boolean).join(' ')}`);
  }
  for (const [key, task] of Object.entries(data.tasks ?? {})) {
    const [projectId] = key.split('/');
    const goalKey = key.split('/').slice(0, 2).join('/');
    const projectName = byId.get(projectId)?.name || projectId;
    if (task.reserved) {
      names.set(JSON.stringify(['task', key]), `${projectName} · ${task.title}`);
      continue;
    }
    const goalName = names.get(JSON.stringify(['goal', goalKey])) || projectName;
    const number = task.seq > 0 ? `T-${task.seq}` : '';
    names.set(JSON.stringify(['task', key]), `${goalName} / ${[number, task.title].filter(Boolean).join(' ')}`);
  }
  return { ...data, names };
}
function WindowControls({ data, query, move }: { data: UsageAnalysisData; query: URLSearchParams; move: (q: URLSearchParams) => void }) {
  const pairs = new Map((data.relations ?? []).map(row => [encodeURIComponent(JSON.stringify([row.account_key, row.label])), `${row.account_key} · ${row.label}`]));
  const picked = query.has('window_account') ? encodeURIComponent(JSON.stringify([query.get('window_account'), query.get('window_label')])) : 'all';
  if (picked !== 'all' && !pairs.has(picked)) pairs.set(picked, `${query.get('window_account')} · ${query.get('window_label')}`);
  return <>{pairs.size > 0 && <SelectionList label={t('한도 창')} selectedKey={picked}
    items={[{ id: 'all', label: t('전체') }, ...[...pairs].map(([id, label]) => ({ id, label }))]}
    onSelectionChange={value => {
      const q = new URLSearchParams(query); q.delete('window_account'); q.delete('window_label');
      if (value && value !== 'all') { const [account, label] = JSON.parse(decodeURIComponent(String(value))) as string[]; q.set('window_account', account); q.set('window_label', label); }
      move(q);
    }} />}
    {(data.relations ?? []).filter(row => row.cycle?.start && row.cycle.end).map(row => <SmallLabelButton key={JSON.stringify([row.account_key, row.label])}
      onPress={() => { const q = periodQuery(query, row.cycle!.start!, row.cycle!.end!); if (q) move(q); }}>
      {t('현재 주기')} · {row.account_key} · {row.label}</SmallLabelButton>)}
  </>;
}
function UsageReadStatus({ read, retry }: { read: UsageRead<UsageAnalysisData>; retry: () => void }) {
  return <>{read.busy && <p role="status">{read.data ? t('새로고침 중') : t('조회 중')}</p>}
    {read.error && <Callout kind="error">{t('조회 실패')} · {read.error}
      {read.data && <span>{t('마지막 확인 {0}', read.data.as_of || '—')}</span>}
      <SmallLabelButton onPress={retry}>{t('다시 시도')}</SmallLabelButton></Callout>}</>;
}
export function UsageScreen({ address }: ScreenProps) {
  const navigate = useNavigate(), visible = useDataSelector(state => state.visible);
  const projects = useHeaderProjects().projects as readonly ProjectPrefix[];
  const mainRef = useRef<HTMLElement>(null);
  const { providers, judge } = useUsageHome();
  const raw = address.query.toString(), query = useMemo(() => initialQuery(new URLSearchParams(raw)), [raw]);
  const path = address.url.pathname;
  const normalized = query.toString();
  const placeKey = path + '?' + normalized;
  useEffect(() => { if (raw !== normalized) navigate(placeKey, { replace: true }); }, [raw, normalized, navigate, placeKey]);
  const [retry, setRetry] = useState(0), revision = useUsageRevision(tables);
  const read = useUsageRead<UsageAnalysisData>('/api/usage?' + apiQuery(query), revision + ':' + retry, visible);
  const data = useMemo(() => read.data ? withNames(read.data, projects) : undefined, [read.data, projects]);
  const [options, setOptions] = useState<UsageAnalysisData | undefined>(undefined);
  if (data && data !== options) setOptions(data);
  const facetData = data || options;
  const { context: placeContext, captureBeforeMove } = useUsagePlace(mainRef, placeKey, Boolean(data));
  const move = (q: URLSearchParams) => { const next = path + '?' + q; if (next !== placeKey) captureBeforeMove(); navigate(next); };
  const selected = readSelection(query.get('pick')), hiddenRates = query.getAll('hide').filter((value): value is UsageRateMetric => value === 'hit' || value === 'reuse');
  const narrowed = data ? narrowQuery(query, data, selected) : null;
  const restored = restorePeriod(query);
  const clear = () => {
    let q = new URLSearchParams(query); for (const key of Object.keys(usageDimensions())) q = setValues(q, key, []);
    q.delete('pick'); move(q);
  };
  return <UsagePlaceContext value={placeContext}><main ref={mainRef} className="usage-screen">
    <h1 className="usage-visually-hidden">{t('사용량')}</h1>
    {visible && <QuotaRefresh />}
    <HeaderTools><GroupingControls query={query} move={move} /></HeaderTools>
    <PeriodForm query={query} move={move} />
    <Facets query={query} data={facetData} providers={providers} fresh={!!data && !read.busy && !read.error} move={move} />
    <div className="usage-controls-row" data-usage-scroll="controls:chips"><FilterChips query={query} data={facetData} providers={providers} move={move} />
      {restored && <SmallLabelButton onPress={() => move(restored)}>{t('기간 되돌리기')}</SmallLabelButton>}
      {narrowed && <SmallLabelButton onPress={() => move(narrowed)}>{t('선택 조건으로 좁히기')}</SmallLabelButton>}
      {data && <WindowControls data={data} query={query} move={move} />}</div>
    <UsageReadStatus read={read} retry={() => setRetry(retry + 1)} />
    {facetData && <UsageResults loading={!data} data={facetData} judge={judge} providers={providers} view={{ selected, hiddenRates }} onClearFilters={clear}
      onSelect={selection => move(setValues(query, 'pick', [JSON.stringify(selection)]))}
      onToggleRate={metric => { const rates = new Set(hiddenRates); if (rates.has(metric)) rates.delete(metric); else rates.add(metric); move(setValues(query, 'hide', [...rates])); }} />}
  </main></UsagePlaceContext>;
}
