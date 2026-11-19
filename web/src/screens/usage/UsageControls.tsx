import { useState } from 'react';
import { Checkbox, Dialog, DialogTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, SmallLabelButton, TextInput } from '../../parts/controls';
import { SelectionList, SurfacePopover } from '../../parts/surfaces';
import type { UsageAnalysisData, UsageProviderInfo } from './charts';
import { usageChoice, usageDimensions } from './charts/format';
import { presetRange, setValues, validRange } from './query';

export type MoveQuery = (query: URLSearchParams) => void;
export function PeriodForm({ query, move }: { query: URLSearchParams; move: MoveQuery }) {
  const [draft, setDraft] = useState(() => ({ from: query.get('from') || '', to: query.get('to') || '', zone: query.get('zone') || 'UTC', period: query.get('period') || 'custom' }));
  const [previous, setPrevious] = useState([query.get('from'), query.get('to'), query.get('zone'), query.get('period')].join('|'));
  const current = [query.get('from'), query.get('to'), query.get('zone'), query.get('period')].join('|');
  const [error, setError] = useState('');
  if (previous !== current) {
    setPrevious(current); setDraft({ from: query.get('from') || '', to: query.get('to') || '', zone: query.get('zone') || 'UTC', period: query.get('period') || 'custom' });
  }
  const apply = () => {
    try {
      const [from, to] = draft.period === 'custom' ? [draft.from, draft.to] : presetRange(draft.period, draft.zone);
      if (!validRange(from, to, draft.zone)) throw new Error();
      const q = new URLSearchParams(query);
      q.set('from', from); q.set('to', to); q.set('zone', draft.zone); q.set('period', draft.period); q.delete('pick'); q.delete('period_before');
      setError(''); move(q);
    } catch { setError(t('기간을 확인해 주세요.')); }
  };
  return <form onSubmit={event => { event.preventDefault(); apply(); }} data-reload-clean>
    <div className="usage-controls-row"><SelectionList label={t('기간')} selectedKey={draft.period}
      items={[['week', t('최근 7일')], ['today', t('오늘')], ['month', t('이번 달')], ['custom', t('직접 지정')]].map(([id, label]) => ({ id, label }))}
      onSelectionChange={key => { if (key) setDraft({ ...draft, period: String(key) }); }} />
      <details open={draft.period === 'custom' || undefined}><summary>{t('직접 지정')}</summary><div className="usage-controls-row">
        {(['from', 'to', 'zone'] as const).map((key, i) => <TextInput key={key} label={[t('시작'), t('끝'), t('시간대')][i]}
          value={draft[key]} onChange={value => setDraft({ ...draft, [key]: value })} />)}
      </div></details><SmallLabelButton type="submit">{t('적용')}</SmallLabelButton></div>
    {error && <p role="alert">{error}</p>}
  </form>;
}
export function GroupingControls({ query, move }: { query: URLSearchParams; move: MoveQuery }) {
  const fields = usageDimensions();
  return <><SelectionList label={t('집계 기준')} selectedKey={query.get('by')}
    items={['provider', 'account', 'model', 'stage', 'goal', 'task'].map(id => ({ id, label: fields[id] }))}
    onSelectionChange={key => { if (key) move(setValues(query, 'by', [String(key)])); }} />
    <SelectionList label={t('집계 단위')} selectedKey={query.get('bucket')}
      items={[['hour', t('시간별')], ['day', t('일별')], ['week', t('주별')]].map(([id, label]) => ({ id, label }))}
      onSelectionChange={key => { if (key) move(setValues(query, 'bucket', [String(key)])); }} /></>;
}
function Facet({ field, query, data, providers, fresh, move }: {
  field: string; query: URLSearchParams; data?: UsageAnalysisData; providers: readonly UsageProviderInfo[]; fresh: boolean; move: MoveQuery;
}) {
  const selected = query.getAll(field).filter(value => field !== 'project' || value !== 'all');
  const choices = new Map((data?.facets?.[field] ?? []).map(choice => [choice.value === null ? 'null' : String(choice.value), fresh ? choice.count : '—']));
  selected.forEach(value => { if (!choices.has(value)) choices.set(value, 0); });
  const label = usageDimensions()[field];
  return <DialogTrigger><SmallLabelButton aria-label={`${label}${selected.length ? ` (${selected.length})` : ''}`}>{label}{selected.length > 0 && ` (${selected.length})`}</SmallLabelButton>
    <SurfacePopover><Dialog aria-label={label} className="surface-popover-dialog usage-facet">
      {[...choices].map(([value, count]) => <Checkbox key={value} className="usage-checkbox" isSelected={selected.includes(value)} onChange={checked => {
        const values = new Set(selected); if (checked) values.add(value); else values.delete(value);
        move(setValues(query, field, [...values]));
      }}><span className="usage-checkbox-mark" aria-hidden="true"><Icon name="check" /></span>{data ? usageChoice(data, field, value === 'null' ? null : value, providers) : value} ({count})</Checkbox>)}
      <SmallLabelButton onPress={() => move(setValues(query, field, []))}>{t('지우기')}</SmallLabelButton>
    </Dialog></SurfacePopover></DialogTrigger>;
}
export function Facets(props: { query: URLSearchParams; data?: UsageAnalysisData; providers: readonly UsageProviderInfo[]; fresh: boolean; move: MoveQuery }) {
  const fields = Object.keys(usageDimensions());
  return <div className="usage-controls-row" role="group" aria-label={t('상세 필터')}>{['project', 'provider', 'account'].map(field => <Facet key={field} field={field} {...props} />)}
    <details><summary>{t('상세 필터')}</summary><div className="usage-controls-row">{fields.filter(key => !['project', 'provider', 'account'].includes(key)).map(field => <Facet key={field} field={field} {...props} />)}</div></details></div>;
}
export function FilterChips({ query, data, providers, move }: { query: URLSearchParams; data?: UsageAnalysisData; providers: readonly UsageProviderInfo[]; move: MoveQuery }) {
  return <>{Object.entries(usageDimensions()).flatMap(([key, label]) => query.getAll(key).filter(value => key !== 'project' || value !== 'all').map(value =>
    <SmallLabelButton key={JSON.stringify([key, value])} onPress={() => move(setValues(query, key, query.getAll(key).filter(v => v !== value)))}>
      {label}: {data ? usageChoice(data, key, value === 'null' ? null : value, providers) : value} · {t('조건 해제')}
    </SmallLabelButton>))}</>;
}
