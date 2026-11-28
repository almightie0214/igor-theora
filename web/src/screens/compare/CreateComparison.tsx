import { useId, useRef, useState } from 'react';
import { useApi, useDataSelector } from '../../data';
import { useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button, Checkbox, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout, Dialog } from '../../parts/surfaces';
import { useRead } from '../workspace/useRead';
import type { ProjectPrefix } from '../board/model';
import { CandidateSearch } from './Candidates';
import { RolePicker } from './RolePicker';
import type { CompareProvider } from './RolePicker';
import { comparisonPlan, suggestedTitle } from './plan';
import { newArm } from './types';
import type { ArmDraft, ModelCatalog, ModelChoice } from './types';

export function CreateComparison({ project, projects = [], titles }: { project: string; projects?: readonly ProjectPrefix[]; titles: readonly string[] }) {
  const [open, setOpen] = useState(false), [busy, setBusy] = useState(false);
  const form = useId();
  return <Dialog title={t('비교 만들기')} description={t('arm과 완료 Task를 고른 뒤 등록합니다.')} wide
    trigger={<IconButton label={t('비교 만들기')} icon="plus" variant="primary" />}
    isOpen={open} onOpenChange={value => { if (!busy) setOpen(value); }} isKeyboardDismissDisabled={busy}
    footer={<><Button isDisabled={busy} onPress={() => setOpen(false)}>{t('취소')}</Button>
      <Button variant="primary" type="submit" form={form} isBusy={busy}>{t('등록')}</Button></>}>
    {open && <ComparisonForm {...{ project, projects, titles, form, busy, setBusy }} close={() => setOpen(false)} />}
  </Dialog>;
}
function ArmFields({ arm, models, providers, tools, update, remove, canRemove }: {
  arm: ArmDraft; models: ModelCatalog; providers: readonly CompareProvider[]; tools: readonly string[]; update: (value: ArmDraft) => void; remove: () => void; canRemove: boolean;
}) {
  return <section className="compare-arm" aria-label={`arm ${arm.key}`}>
    <div className="compare-row"><TextInput label={t('이름')} value={arm.name} onChange={name => update({ ...arm, name })}
      pattern="[a-z0-9]{1,12}" maxLength={12} isRequired />
      <IconButton label={t('삭제')} icon="trash" isDisabled={!canRemove} onPress={remove} /></div>
    <RolePicker label={t('구현자')} models={models} providers={providers} value={arm.implementer} onChange={implementer => update({ ...arm, implementer })} />
    <RolePicker label={t('리뷰어 (선택)')} models={models} providers={providers} value={arm.reviewer} onChange={reviewer => update({ ...arm, reviewer })} optional />
    <h4>{t('뺄 도구')}</h4><div>{tools.map(tool => <Checkbox className="compare-check" key={tool} isSelected={arm.without.includes(tool)}
      onChange={checked => update({ ...arm, without: checked ? [...arm.without, tool] : arm.without.filter(name => name !== tool) })}>
      {tool}</Checkbox>)}</div>
    <TextInput label={t('계약 폴더 (선택)')} placeholder={t('프로젝트 루트 기준 상대 경로')} value={arm.contracts}
      onChange={contracts => update({ ...arm, contracts })} />
  </section>;
}
function ComparisonForm({ project, projects, titles, form, busy, setBusy, close }: {
  project: string; projects: readonly ProjectPrefix[]; titles: readonly string[]; form: string; busy: boolean; setBusy: (busy: boolean) => void; close: () => void;
}) {
  const api = useApi(), navigate = useNavigate();
  const providers = useDataSelector(state => (state.sources[project]?.providers ?? state.sources[state.currentProject]?.providers ?? []) as readonly CompareProvider[]);
  const [initialTitle] = useState(() => suggestedTitle(titles, new Date()));
  const [title, setTitle] = useState(initialTitle), [grader, setGrader] = useState<ModelChoice | null>(null);
  const [arms, setArms] = useState(() => [newArm(1, 'a'), newArm(2, 'b')]), nextKey = useRef(3);
  const [tools, setTools] = useState<readonly string[]>([]), [selected, setSelected] = useState<readonly string[]>([]);
  const [error, setError] = useState(''), pending = useRef<Promise<void> | null>(null);
  const [retry, setRetry] = useState(0);
  const settings = useRead<{ models: ModelCatalog }>([{ key: 'settings', path: '/api/settings', revision: String(retry) }], true).settings;
  const dirty = title !== initialTitle || !!grader || arms.length !== 2 || arms.some((arm, index) =>
    arm.name !== ['a', 'b'][index] || arm.implementer || arm.reviewer || arm.contracts || arm.without.length) || !!selected.length;
  useReloadDraft(() => dirty, () => pending.current ?? Promise.resolve());
  const submit = async () => {
    if (pending.current) return;
    try {
      const plan = comparisonPlan(title, grader, arms, selected);
      setBusy(true); setError('');
      const request = api.post<{ goal: string }>('/compare/add', plan, { project }).then(result => {
        close(); navigate(`/compare/report/${result.goal}?project=${encodeURIComponent(project)}`);
      });
      pending.current = request;
      await request;
    } catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = null; setBusy(false); }
  };
  return <form id={form} onSubmit={event => { event.preventDefault(); void submit(); }}>
    <fieldset className="compare-fields" disabled={busy}>
      <TextInput label={t('제목')} value={title} onChange={setTitle} maxLength={40} isRequired />
      {settings.error && <Callout kind="error">{settings.error}<SmallLabelButton onPress={() => setRetry(retry + 1)}>{t('다시 시도')}</SmallLabelButton></Callout>}
      <RolePicker label={t('심판')} models={settings.data?.models ?? {}} providers={providers} value={grader} onChange={setGrader} />
      {arms.map(arm => <ArmFields key={arm.key} {...{ arm, tools, providers }} models={settings.data?.models ?? {}}
        canRemove={arms.length > 2} remove={() => setArms(arms.filter(item => item.key !== arm.key))}
        update={value => setArms(arms.map(item => item.key === value.key ? value : item))} />)}
      <SmallLabelButton onPress={() => {
        let n = 1; while (arms.some(arm => arm.name === `arm${n}`)) n++;
        setArms([...arms, newArm(nextKey.current++, `arm${n}`)]);
      }}>{t('arm 추가')}</SmallLabelButton>
      <CandidateSearch project={project} projects={projects} selected={selected} onChange={setSelected} onTools={setTools} />
    </fieldset>
    {error && <Callout kind="error">{error}</Callout>}
  </form>;
}
