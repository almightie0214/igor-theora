import { useEffect, useMemo, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button, MultilineInput, SmallLabelButton } from '../../parts/controls';
import { Callout, ModalDialog, SelectionList } from '../../parts/surfaces';
import { sourceProjectNamesKey } from '../board/model';

function DialogClosedSignal({ onClosed }: { onClosed?: () => void }) {
  const latest = useRef(onClosed);
  useEffect(() => { latest.current = onClosed; }, [onClosed]);
  useEffect(() => () => { latest.current?.(); }, []);
  return null;
}

/** Controlled registration dialog owned above display-mode branches so drafts survive resize and collapse. */
export function GoalImportDialog({ project, isOpen, onOpenChange, onClosed }: {
  project: string; isOpen: boolean; onOpenChange: (open: boolean) => void; onClosed?: () => void;
}) {
  const api = useApi();
  const { projects: registry } = useHeaderProjects();
  const sourceNames = useDataSelector(state => sourceProjectNamesKey(state.sources));
  const items = useMemo(() => {
    const byId = new Map<string, string>();
    for (const entry of registry) {
      if (!entry.error) byId.set(entry.id, entry.name || entry.id);
    }
    for (const [id, name] of JSON.parse(sourceNames) as [string, string][]) {
      if (!byId.has(id)) byId.set(id, name || id);
    }
    if (project && !byId.has(project)) byId.set(project, project);
    return [...byId.entries()].map(([id, label]) => ({ id, label }));
  }, [registry, sourceNames, project]);
  const [source, setSource] = useState(project), [text, setText] = useState('');
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [wasOpen, setWasOpen] = useState(isOpen);
  const pending = useRef<Promise<void> | null>(null);
  if (isOpen !== wasOpen) {
    setWasOpen(isOpen);
    if (isOpen) {
      if (text === '') setSource(project);
      setError('');
    }
  }
  useReloadDraft(() => text !== '' || (isOpen && source !== project), () => pending.current ?? Promise.resolve());
  async function send(close: () => void) {
    if (pending.current) return;
    if (!source) { setError(t('Goal을 등록할 프로젝트를 고르세요.')); return; }
    let card: unknown;
    try { card = JSON.parse(text); }
    catch { setError(t('Goal JSON을 확인하세요.')); return; }
    if (!card || typeof card !== 'object' || Array.isArray(card)) { setError(t('Goal JSON을 확인하세요.')); return; }
    setBusy(true); setError('');
    const request = api.post('/goal/add', card, { project: source }).then(() => { setText(''); close(); });
    pending.current = request.catch(() => {});
    try { await request; }
    catch (failure) { setError(String((failure as Error).message)); }
    finally { pending.current = null; setBusy(false); }
  }
  return <ModalDialog title={t('Goal 추가')} wide isOpen={isOpen}
    onOpenChange={next => { if (!next && busy) return; onOpenChange(next); }}
    description={t('Goal JSON을 붙여 넣습니다. design은 Markdown입니다.')} isKeyboardDismissDisabled={busy}
    footer={close => <>
      <Button autoFocus isDisabled={busy} onPress={close}>{t('취소')}</Button>
      <Button variant="primary" isBusy={busy} onPress={() => { void send(close); }}>{t('추가')}</Button>
    </>}>
    <SelectionList label={t('프로젝트')} selectedKey={source || null} onSelectionChange={id => setSource(String(id ?? ''))}
      isDisabled={busy} items={items} />
    <MultilineInput label="Goal JSON" value={text} onChange={setText} isDisabled={busy} />
    {error && <Callout kind="error">{error}</Callout>}
    <DialogClosedSignal onClosed={onClosed} />
  </ModalDialog>;
}

/** The manual card registration path remains available beside new conversations. */
export function GoalImport({ project }: { project: string }) {
  const [open, setOpen] = useState(false);
  return <>
    <SmallLabelButton onPress={() => setOpen(true)}>{t('Goal 추가')}</SmallLabelButton>
    <GoalImportDialog project={project} isOpen={open} onOpenChange={setOpen} />
  </>;
}
