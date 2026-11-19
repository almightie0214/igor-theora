import { useEffect, useState } from 'react';
import { Checkbox } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useRead } from '../workspace/useRead';
import { candidateLabel, taskKey } from './types';
import type { CandidatePage } from './types';

export function CandidateSearch({ project, selected, onChange, onTools }: {
  project: string; selected: readonly string[]; onChange: (value: readonly string[]) => void; onTools: (tools: readonly string[]) => void;
}) {
  const [search, setSearch] = useState('');
  return <div><h3>{t('Task 선택')} · <output>{t('선택 {0}개', selected.length)}</output></h3>
    <TextInput label={t('완료 Task 검색')} value={search} onChange={setSearch} placeholder={t('id · 제목 · spec 검색')} />
    <CandidateResults key={search} {...{ project, search, selected, onChange, onTools }} />
  </div>;
}
function CandidateResults({ project, search, selected, onChange, onTools }: {
  project: string; search: string; selected: readonly string[]; onChange: (value: readonly string[]) => void; onTools: (tools: readonly string[]) => void;
}) {
  const [pages, setPages] = useState(1), [retry, setRetry] = useState(0);
  const reads = useRead<CandidatePage>(Array.from({ length: pages }, (_, index) => ({ key: String(index + 1), project,
    path: `/api/compare/candidates?q=${encodeURIComponent(search)}&page=${index + 1}`, revision: String(retry) })), true);
  const first = reads['1'], last = reads[String(pages)];
  const rows = Object.values(reads).flatMap(read => read.data?.rows ?? []);
  // The server owns the list of removable tools; this is delivered after a successful read only.
  const tools = first.data?.without_tools;
  useEffect(() => { if (tools) onTools(tools); }, [tools, onTools]);
  return <div className="compare-candidates">
    {rows.map(row => { const key = taskKey(row); return <Checkbox className="compare-check" key={key} isSelected={selected.includes(key)}
      onChange={checked => onChange(checked ? [...selected, key] : selected.filter(id => id !== key))}>
      <span className="surface-check"><Icon name="check" /></span><span>{candidateLabel(row)} · touches {row.touches}</span>
    </Checkbox>; })}
    {!rows.length && !first.error && <p role="status">{first.phase === 'ready' ? t('비교 가능한 완료 Task가 없습니다') : t('불러오는 중…')}</p>}
    {last.error && <Callout kind="error">{last.error}<SmallLabelButton onPress={() => setRetry(retry + 1)}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {(first.data?.total ?? 0) > pages * 50 && <SmallLabelButton isDisabled={!last.fresh} onPress={() => setPages(pages + 1)}>{t('더 보기')}</SmallLabelButton>}
  </div>;
}
