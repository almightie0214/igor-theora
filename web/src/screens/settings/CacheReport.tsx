import { useEffect, useMemo, useState } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { Callout } from '../../parts/surfaces';
import { SmallLabelButton } from '../../parts/controls';
import { useMedia } from '../../shell/environment';
import { TimeTag } from '../../parts/controls';
import { message } from './SettingsController';
import { TranslatedSlot } from './fields';

type Row = { provider: string; model: string; effect: number | null; counts: Record<string, number> };
type Report = { rows: Row[]; since?: string };
const reasons = [
  ['compaction', '압축'], ['prefix', '앞부분 변경'], ['target', '모델·계정 변경'],
  ['gap_5_60', '간격 5–60분'], ['gap_60', '간격 60분 이상'], ['unknown', '원인 불명'],
] as const;
const breaks = (row: Row) => reasons.reduce((sum, [key]) => sum + (row.counts[key] || 0), 0);
const average = (row: Row) => breaks(row) ? (row.counts.reinput || 0) / breaks(row) : null;
function ReadModel({ name }: { name: string }) {
  const mobile = useMedia('(width < 689px)'), [open, setOpen] = useState(false);
  return mobile ? <AriaButton className="settings-read" aria-expanded={open} onPress={() => setOpen(!open)}>{name}</AriaButton> : <span title={name}>{name}</span>;
}
export function SettingsTime({ at }: { at?: string | null }) {
  const visible = useDataSelector(state => state.visible), [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [visible]);
  return <TimeTag at={at ?? undefined} now={now} />;
}
export function CacheReport() {
  const api = useApi();
  const [report, setReport] = useState<Report | null>(null), [error, setError] = useState('');
  const [request, setRequest] = useState(0);
  useEffect(() => {
    const abort = new AbortController();
    void api.get<Report>('/api/settings/cache', { signal: abort.signal }).then(value => {
      if (!abort.signal.aborted) { setReport(value); setError(''); }
    }, failure => { if (!abort.signal.aborted) setError(message(failure)); });
    return () => abort.abort();
  }, [api, request]);
  const columns = useMemo<readonly TableColumn<Row>[]>(() => [
    { id: 'model', label: t('모델'), rowHeader: true, kind: 'title', minWidth: 160, render: row => <ReadModel name={row.model} />, sortValue: row => row.model },
    { id: 'effect', label: t('효과'), kind: 'number', minWidth: 96, sortValue: row => row.effect,
      render: row => row.effect == null ? '—' : `${Math.abs(row.effect).toFixed(1)}% ${row.effect < 0 ? t('절약') : t('더 씀')}` },
    { id: 'breaks', label: t('끊김'), kind: 'number', minWidth: 64, sortValue: breaks, render: row => breaks(row).toLocaleString() },
    { id: 'reinput', label: t('평균 재입력'), kind: 'number', minWidth: 96, sortValue: average,
      render: row => average(row) === null ? '—' : Math.round(average(row)!).toLocaleString() },
    { id: 'reasons', label: t('원인'), minWidth: 160, render: row => reasons.filter(([key]) => row.counts[key] > 0)
      .sort(([a], [b]) => row.counts[b] - row.counts[a]).map(([key, label]) => `${t(label)} ${row.counts[key].toLocaleString()}`).join(' · ') },
  ], []);
  const providers = [...new Set((report?.rows ?? []).map(row => row.provider))];
  return <>
    {error && <Callout kind="error">{error}<SmallLabelButton onPress={() => setRequest(request + 1)}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {!report && !error && <p role="status">{t('불러오는 중…')}</p>}
    {report && <DataTable label={t('프롬프트 캐시')} widthKey="cache" room="model" saved={['effect', 'breaks', 'reinput', 'reasons']} columns={columns}
      items={providers.map(provider => ({ type: 'group', id: provider, label: provider,
        rows: report.rows.filter(row => row.provider === provider).map(row => ({ id: `${provider}:${row.model}`, value: row, textValue: row.model })) }))}
      emptyState={t('최근 7일 기록 없음')} />}
    <p className="settings-note"><TranslatedSlot text={t('집계 시작 {0} · 최근 7일 · 입력 토큰 환산(모델별 캐시 읽기·쓰기 단가 배수) · 효과는 캐시 유지가 없었다면 5분 뒤 만료됐다고 보고 셉니다', '\u0000')}><SettingsTime at={report?.since} /></TranslatedSlot></p>
  </>;
}
