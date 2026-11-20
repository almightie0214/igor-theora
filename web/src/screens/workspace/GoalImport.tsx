import { useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { Button, MultilineInput, SmallLabelButton } from '../../parts/controls';
import { Callout, Dialog, SelectionList } from '../../parts/surfaces';

/** The manual card registration path remains available beside new conversations. */
export function GoalImport({ project }: { project: string }) {
  const api = useApi(), sources = useDataSelector(state => state.sources);
  const [source, setSource] = useState(project), [text, setText] = useState('');
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const pending = useRef(false);
  async function send(close: () => void) {
    if (pending.current) return;
    if (!source) { setError(t('Goal을 등록할 프로젝트를 고르세요.')); return; }
    let card: unknown;
    try { card = JSON.parse(text); }
    catch { setError(t('Goal JSON을 확인하세요.')); return; }
    if (!card || typeof card !== 'object' || Array.isArray(card)) { setError(t('Goal JSON을 확인하세요.')); return; }
    pending.current = true; setBusy(true); setError('');
    try { await api.post('/goal/add', card, { project: source }); setText(''); close(); }
    catch (failure) { setError(String((failure as Error).message)); }
    finally { pending.current = false; setBusy(false); }
  }
  return <Dialog title={t('Goal 추가')} wide trigger={<SmallLabelButton>{t('Goal 추가')}</SmallLabelButton>}
    description={t('Goal JSON을 붙여 넣습니다. design은 Markdown입니다.')} isKeyboardDismissDisabled={busy}
    onOpenChange={open => { if (open) setError(''); }} footer={close => <>
      <Button autoFocus isDisabled={busy} onPress={close}>{t('취소')}</Button>
      <Button variant="primary" isBusy={busy} onPress={() => { void send(close); }}>{t('추가')}</Button>
    </>}>
    <SelectionList label={t('프로젝트')} selectedKey={source || null} onSelectionChange={id => setSource(String(id ?? ''))}
      isDisabled={busy} items={Object.entries(sources).map(([id, snapshot]) => ({ id, label: snapshot.project?.name || id }))} />
    <MultilineInput label="Goal JSON" value={text} onChange={setText} isDisabled={busy} />
    {error && <Callout kind="error">{error}</Callout>}
  </Dialog>;
}
