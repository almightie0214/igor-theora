import { useEffect, useRef, useState } from 'react';
import { Radio, RadioGroup } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout, ModalDialog, SelectionList } from '../../parts/surfaces';
import { FolderPickerDialog } from '../folder-picker';
import { canClone, editTitle, existingRepo, inspectActions, inspectBranches, inspectStatus } from './model';
import type { Edit } from './model';
import { useProjectForm } from './useProjectForm';

type Form = ReturnType<typeof useProjectForm>;
function PathFields({ form, add }: { form: Form; add: boolean }) {
  const [picker, setPicker] = useState(false), input = useRef<HTMLInputElement>(null);
  useEffect(() => { input.current?.focus(); }, []);
  return <>
    <div className="project-path-field"><TextInput label={t('경로')} value={form.path} inputRef={input}
      isDisabled={form.busy} onChange={form.changePath} isRequired />
      <SmallLabelButton isDisabled={form.busy} onPress={() => setPicker(true)}>{t('찾아보기')}</SmallLabelButton></div>
    <FolderPickerDialog isOpen={picker} onOpenChange={setPicker} initialPath={form.path} onPick={form.changePath} />
    {form.data && <>
      <p role="status">{inspectStatus(form.data)}</p>
      {canClone(form.data) && <RadioGroup className="project-start" aria-label={t('새 저장소')} value={form.start}
        onChange={form.setStart} isDisabled={form.busy}>
        <Radio className="project-start-option" value="init">{t('새 저장소')}</Radio><Radio className="project-start-option" value="clone">{t('저장소 주소에서 가져오기')}</Radio>
      </RadioGroup>}
      {form.start === 'clone' && canClone(form.data)
        ? <TextInput label={t('저장소 주소')} value={form.clone} onChange={form.setClone} isDisabled={form.busy} />
        : add && <BranchFields form={form} />}
      <p>{inspectActions(form.data, form.start === 'clone')}</p>
      {!!form.data.failures?.length && <Callout kind="error">{form.data.failures.join('\n')}</Callout>}
    </>}
  </>;
}
function BranchFields({ form }: { form: Form }) {
  if (!form.data) return null;
  const existing = existingRepo(form.data);
  return <>
    {existing && <SelectionList label={t('통합 브랜치')} selectedKey={form.choice} isDisabled={form.busy}
      onSelectionChange={key => form.setChoice(String(key ?? ''))}
      items={[...inspectBranches(form.data).map(name => ({ id: name, label: name })), { id: '', label: t('새 브랜치…') }]} />}
    {(!existing || !form.choice) && <TextInput label={t('브랜치 이름')} value={form.branch}
      onChange={form.setBranch} isDisabled={form.busy} />}
  </>;
}
function removalDescription(edit: Edit) {
  if (edit.kind !== 'remove') return undefined;
  const running = (edit.project?.snapshot?.counts as Record<string, number> | undefined)?.running ?? 0;
  return `${edit.project?.name} · ` + t('목록에서만 뺍니다. 폴더와 기록은 남습니다.') + ' ' +
    t('실행 중 Task {0}개를 취소하고 끝날 때까지 기다립니다.', running);
}
const confirmLabel = (edit: Edit) => edit.kind === 'remove' ? t('제거') : edit.kind === 'add' ? t('추가') : t('저장');
export function ProjectDialog({ edit, onClose, onSuccess }: {
  edit: Edit; onClose: () => void; onSuccess: (result: { output?: string; warn?: boolean }) => void;
}) {
  const form = useProjectForm(edit), input = useRef<HTMLInputElement>(null);
  useEffect(() => { input.current?.focus(); }, []);
  const close = () => { form.cancel(); onClose(); };
  const hasPath = edit.kind === 'add' || edit.kind === 'move';
  const submit = () => { void form.submit(result => { onSuccess(result); onClose(); }); };
  return <ModalDialog isOpen title={editTitle(edit.kind)} description={removalDescription(edit)} onOpenChange={open => { if (!open) close(); }}
    footer={<><Button onPress={close}>{t('취소')}</Button>
      <Button variant={edit.kind === 'remove' ? 'dangerConfirm' : 'primary'} isBusy={form.busy}
        isDisabled={edit.kind === 'add' && !form.data} onPress={submit}>
        {confirmLabel(edit)}</Button></>}>
    <form className="project-form" onSubmit={event => { event.preventDefault(); submit(); }} onKeyDown={event => {
      if (event.key !== 'Enter' || !(event.target instanceof HTMLInputElement) || !event.currentTarget.contains(event.target)) return;
      event.preventDefault();
      if (!event.nativeEvent.isComposing && !event.repeat) submit();
    }}>
      {edit.kind === 'prefix' && <TextInput label={t('Goal 접두')} value={form.prefix} onChange={form.setPrefix}
        inputRef={input} isDisabled={form.busy} description={t('대문자 1~3자 · G·T 제외 · 다른 프로젝트와 겹칠 수 없음')} />}
      {(edit.kind === 'add' || edit.kind === 'rename') && <TextInput label={t('이름')} value={form.name}
        onChange={form.changeName} inputRef={edit.kind === 'rename' ? input : undefined} isDisabled={form.busy} />}
      {hasPath && <PathFields form={form} add={edit.kind === 'add'} />}
      {form.error && <Callout kind="error">{form.error}</Callout>}
    </form>
  </ModalDialog>;
}
