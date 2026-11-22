import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useConsoleData } from '../../data';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button } from '../../parts/controls';
import { Callout, ModalDialog, SelectionList } from '../../parts/surfaces';
import { EffortSlider } from '../chat-models/EffortSlider';
import { chooseEffort, chooseModel, effortDisplay, initialModel } from '../chat-models/model-calc';
import type { ModelChoice, ModelSettings, ProviderID } from '../chat-models';
import type { InboxRow, Notice } from './model';

type Settings = ModelSettings & { models_shown?: readonly string[] };
// Only the request-owned fields go to /design/send, never a catalog context window.
const sendModel = ({ provider, model, effort = '', service_tier }: ModelChoice) => ({ provider, model, effort, ...(service_tier ? { service_tier } : {}) });
const modelKey = (choice: ModelChoice | null) =>
  choice ? JSON.stringify([choice.provider, choice.model, choice.effort ?? '', choice.service_tier ?? '']) : '';
export function RetroStart({ row, close, navigate }: { row: InboxRow; close: () => void; navigate: (path: string) => void }) {
  const api = useApi(), store = useConsoleData();
  const [settings, setSettings] = useState<Settings | null>(null), [model, setModel] = useState<ModelChoice | null>(null);
  const [error, setError] = useState(''), [note, setNote] = useState(''), [busy, setBusy] = useState(false);
  const initial = useRef<ModelChoice | null>(null);
  const pending = useRef<Promise<void> | null>(null);
  useReloadDraft(() => settings !== null && modelKey(model) !== modelKey(initial.current), () => pending.current ?? Promise.resolve());
  useEffect(() => {
    const controller = new AbortController();
    void api.get<Settings>('/api/settings', { signal: controller.signal }).then(settings => {
      if (controller.signal.aborted) return;
      const loaded = initialModel(settings);
      initial.current = loaded;
      setSettings(settings); setModel(loaded);
    }, failure => { if (!controller.signal.aborted) setError(String(failure.message)); });
    return () => controller.abort();
  }, [api]);
  const select = (value: string) => {
    if (!settings || busy) return;
    const colon = value.indexOf(':');
    const result = chooseModel({ provider: value.slice(0, colon) as ProviderID, model: value.slice(colon + 1) }, model, settings);
    // Changing the retro model starts a new choice, not a room-model save.
    setModel({ provider: result.model.provider, model: result.model.model, effort: result.model.effort });
    setNote(result.note ? t('이 모델의 지원에 맞춰 추론을 바꿨습니다.') : '');
  };
  const submit = async () => {
    if (pending.current || !settings || !model?.provider || !model.model) return;
    setBusy(true); setError('');
    const request = (async () => {
      const notices = store.getSnapshot().sources[row.project]?.inbox as readonly Notice[] | undefined;
      if (!notices?.some(notice => notice.kind === 'retro' && notice.id === row.id)) throw new Error(t('카드가 더 이상 열려 있지 않습니다.'));
      const detail = await api.get<{ source: string }>(`/api/retro-card/${encodeURIComponent(row.id!)}`, { project: row.project });
      const result = await api.post<{ chat: number }>('/design/send', { chat: 0, text: `retro 카드 ${row.id}를 상담하자`,
        attachments: [{ name: row.id + '.md', mime: 'text/plain', data: detail.source }], model: sendModel(model) }, { project: row.project });
      close(); navigate(`/design/${result.chat}?source=${encodeURIComponent(row.project)}`);
    })();
    pending.current = request.catch(() => {});
    try { await request; }
    catch (failure) { setError(String((failure as Error).message)); }
    finally { pending.current = null; setBusy(false); }
  };
  const selected = model ? `${model.provider}:${model.model}` : null;
  const choices = [...new Set([...(settings?.models_shown ?? []), ...(selected ? [selected] : [])])];
  return <ModalDialog isOpen title={t('설계 상담 시작')} description={t('회고 카드 {0}를 상담할 모델과 추론을 고릅니다.', row.id)}
    onOpenChange={open => { if (!open && !pending.current) close(); }} isKeyboardDismissDisabled={busy}
    footer={<><Button isDisabled={busy} onPress={close}>{t('취소')}</Button>
      <Button variant="primary" isBusy={busy} isDisabled={!settings || !model} onPress={() => { void submit(); }}>{t('설계 시작')}</Button></>}>
    {!settings && !error && <p role="status">{t('모델 설정을 불러오는 중…')}</p>}
    <fieldset disabled={busy} className="inbox-model-fields" inert={busy}>
      <SelectionList label={t('모델')} selectedKey={selected ?? ''} isDisabled={!settings || busy}
        items={[{ id: '', label: t('모델 선택') }, ...choices.map(id => ({ id, label: id.replace(':', ' / ') }))]}
        onSelectionChange={key => { if (key) select(String(key)); else setModel(null); }} />
      {settings && <EffortSlider display={effortDisplay(settings.models, model)} value={model?.effort || ''}
        onCommit={index => { if (!busy) setModel(chooseEffort(model, settings.models, index)); }} />}
    </fieldset>
    {note && <p role="status">{note}</p>}{error && <Callout kind="error">{error}</Callout>}
  </ModalDialog>;
}
