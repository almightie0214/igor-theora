import { useEffect, useState } from 'react';
import { t } from '../../app/language';
import { Checkbox, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useRead } from '../workspace/useRead';
import type { ProjectPrefix } from '../board/model';
import { candidateLabel, taskKey } from './types';
import type { CandidatePage } from './types';

export function CandidateSearch({ project, projects = [], selected, onChange, onTools }: {
  project: string; projects?: readonly ProjectPrefix[]; selected: readonly string[]; onChange: (value: readonly string[]) => void; onTools: (tools: readonly string[]) => void;
}) {
  const [search, setSearch] = useState('');
  return <div><h3>{t('Task 선택')} · <output>{t('선택 {0}개', selected.length)}</output></h3>
    <TextInput label={t('완료 Task 검색')} value={search} onChange={setSearch} placeholder={t('id · 제목 · spec 검색')} />
    <CandidateResults key={search} {...{ project, projects, search, selected, onChange, onTools }} />
  </div>;
}
function CandidateResults({ project, projects, search, selected, onChange, onTools }: {
  project: string; projects: readonly ProjectPrefix[]; search: string; selected: readonly string[]; onChange: (value: readonly string[]) => void; onTools: (tools: readonly string[]) => void;
}) {
  const [pages, setPages] = useState(1), [retries, setRetries] = useState<Readonly<Record<string, number>>>({});
  const reads = useRead<CandidatePage>(Array.from({ length: pages }, (_, index) => ({ key: String(index + 1), project,
    path: `/api/compare/candidates?q=${encodeURIComponent(search)}&page=${index + 1}`, revision: String(retries[index + 1] ?? 0) })), true);
  const first = reads['1'], complete = Object.values(reads).every(read => read.fresh);
  const totalPages = first.data ? Math.max(1, Math.ceil(first.data.total / 50)) : '—';
  const rows = Object.values(reads).flatMap(read => read.data?.rows ?? []);
  // The server owns the list of removable tools; this is delivered after a successful read only.
  const tools = first.data?.without_tools;
  useEffect(() => { if (tools) onTools(tools); }, [tools, onTools]);
  return <div className="compare-candidates">
    {rows.map(row => { const key = taskKey(row); return <Checkbox className="compare-check" key={key} isSelected={selected.includes(key)}
      onChange={checked => onChange(checked ? [...selected, key] : selected.filter(id => id !== key))}>
      <span>{candidateLabel(row, project, projects)} · touches {row.touches}</span>
    </Checkbox>; })}
    {!rows.length && !first.error && <p role="status">{first.phase === 'ready' ? t('비교 가능한 완료 Task가 없습니다') : t('불러오는 중…')}</p>}
    {Object.entries(reads).filter(([, read]) => read.error).map(([page, read]) => <Callout key={page} kind="error">
      {t('{0} / {1} 페이지', page, totalPages)} · {read.error}
      <SmallLabelButton onPress={() => setRetries(previous => ({ ...previous, [page]: (previous[page] ?? 0) + 1 }))}>{t('다시 시도')}</SmallLabelButton>
    </Callout>)}
    {(first.data?.total ?? 0) > pages * 50 && <SmallLabelButton isDisabled={!complete} onPress={() => setPages(pages + 1)}>{t('더 보기')}</SmallLabelButton>}
  </div>;
}
