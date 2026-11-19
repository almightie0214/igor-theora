import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton, IconToggle, TextInput } from '../../parts/controls';
import { SelectionList } from '../../parts/surfaces';
import type { MenuOption } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from './contract';
import { SaveState, Section, useFieldFeedback } from './fields';
import { JudgeCap } from './JudgeCap';
import { JudgeKey } from './JudgeKey';
import { message } from './SettingsController';
import type { Values } from './types';

function Choose({ label, value, choices, change }: { label: string; value: string; choices: readonly MenuOption[]; change: (value: string) => void }) {
  return <SelectionList label={label} selectedKey={value} items={choices} onSelectionChange={key => { if (key !== null) change(String(key)); }} />;
}
function ChatModel({ value, change }: { value: string; change: (value: string) => void }) {
  const { controller, snapshot } = useSettings();
  const [models, setModels] = useState<Record<string, { id: string; listed?: boolean }[]>>({});
  const [loading, setLoading] = useState(true), [error, setError] = useState('');
  useEffect(() => {
    const abort = new AbortController();
    void controller.api.get<typeof models>('/api/settings/models', { signal: abort.signal }).then(data => {
      if (!abort.signal.aborted) { setModels(data); setLoading(false); }
    }, failure => { if (!abort.signal.aborted) { setError(message(failure)); setLoading(false); } });
    return () => abort.abort();
  }, [controller]);
  const connected = [...new Set((snapshot.data?.accounts ?? []).filter(account => account.connected && !['agy', 'claudecode'].includes(account.provider)).map(account => account.provider))];
  const choices: MenuOption[] = [{ id: '', label: t('모델 선택') }];
  for (const provider of connected) for (const model of models[provider] ?? []) {
    if (model.listed !== false) choices.push({ id: `${provider}:${model.id}`, label: model.id, description: provider });
  }
  if (value && !choices.some(item => item.id === value)) choices.push({ id: value, label: value, isDisabled: true });
  return <><Choose label={t('채팅 모델')} value={value} choices={choices} change={change} />
    <p role="status">{loading ? t('목록 받는 중…') : error || t('연결된 계정의 모델만 고를 수 있습니다.')}</p></>;
}
function JudgeMethod() {
  const { controller, snapshot } = useSettings(), judge = snapshot.data?.judge;
  const feedback = useFieldFeedback('judge-settings');
  const form = useSettingsForm('judge-settings', { mode: judge?.mode ?? 'jev', url: judge?.url ?? '',
    localModel: judge?.mode === 'local' ? judge.model ?? '' : '', chatModel: judge?.mode === 'chat' ? `${judge.provider}:${judge.model}` : '' });
  const value = form.value, patch = (next: Partial<typeof value>) => form.change({ ...value, ...next });
  const root = useRef<HTMLDivElement>(null), saving = snapshot.saves.get('judge-settings')?.phase === 'saving';
  const cancel = async () => { await controller.cancelForm('judge-settings'); root.current?.querySelector('button')?.focus(); };
  const save = () => {
    const colon = value.chatModel.indexOf(':');
    const payload = value.mode === 'local' ? { mode: value.mode, url: value.url.trim(), model: value.localModel.trim() } :
      value.mode === 'chat' ? { mode: value.mode, provider: value.chatModel.slice(0, colon), model: value.chatModel.slice(colon + 1) } : { mode: value.mode };
    controller.schedule('judge-settings', { path: '/judge/settings', revision: true, payload,
      onSuccess: () => controller.clearForm('judge-settings', form.generation ?? 0),
    }, '', 0);
  };
  return <div className="settings-stack" ref={root}>
    <Choose label={t('판정 방식')} value={value.mode} change={mode => patch({ mode })} choices={[
      { id: 'jev', label: 'Jev (TypeSafe)' }, { id: 'local', label: t('로컬 서버') },
      { id: 'chat', label: t('채팅 모델') }, { id: 'google', label: 'Google Decision' },
    ]} />
    {value.mode === 'local' && <>
      <TextInput {...feedback} label={t('서버 주소')} type="url" value={value.url} onChange={url => patch({ url })} />
      <TextInput {...feedback} label={t('모델 이름')} value={value.localModel} onChange={localModel => patch({ localModel })}
        description={t('입력이 길면 서버가 자를 수 있음(Laya 512~1,024 토큰)')} />
    </>}
    {value.mode === 'chat' && <ChatModel value={value.chatModel} change={chatModel => patch({ chatModel })} />}
    <div className="settings-actions"><SmallLabelButton isDisabled={saving} onPress={() => { void cancel(); }}>{t('취소')}</SmallLabelButton><SmallLabelButton isBusy={saving} onPress={save}>{t('저장')}</SmallLabelButton></div>
    <SaveState id="judge-settings" />
    <div hidden={value.mode !== 'jev'}><JudgeCap /><JudgeKey service="typesafe" /></div>
  </div>;
}
export function JudgeSection() {
  const { controller, snapshot } = useSettings(), judge = snapshot.data?.judge;
  const toggle = (enabled: boolean) => controller.schedule('judge', {
    path: '/judge/enabled', payload: { enabled }, apply: (data, payload) => ({ ...data, judge: { ...data.judge, enabled: Boolean(payload.enabled) } }),
    onSuccess: () => { void controller.refresh(); },
  });
  const status = !judge?.enabled ? t('꺼짐') : judge.ready ? t('사용 중') : judge.mode === 'chat' ? t('계정 없음') : t('키 없음');
  return <Section id="judge" title={t('판정')} description={t('사용 안 함은 켜기·끄기로 바꿉니다. 다시 켜면 저장된 방식을 씁니다.')}
    actions={<IconToggle label={t('판정 사용')} icon="power" isSelected={!!judge?.enabled} onChange={toggle} />}>
    <SaveState id="judge" /><p role="status">{status}</p>
    {!!judge?.unused?.length && <><p>{t('판정을 쓰지 않는 기능')}</p><ul>{judge.unused.map(id => <li key={id}>{t(`judge.unused.${id}`)}</li>)}</ul></>}
    <JudgeMethod /><JudgeKey service="google" />
  </Section>;
}
export function RetrievalSection() {
  const { controller, snapshot } = useSettings(), retrieval = snapshot.data?.retrieval ?? {};
  const feedback = useFieldFeedback('retrieval');
  const form = useSettingsForm<Values>('retrieval', { method: 'decision', provider: 'gemini', model: 'gemini-embedding-001', url: '', ...retrieval });
  const value = form.value, patch = (next: Values) => form.change({ ...value, ...next });
  const root = useRef<HTMLDivElement>(null), saving = snapshot.saves.get('retrieval')?.phase === 'saving';
  const cancel = async () => { await controller.cancelForm('retrieval'); root.current?.querySelector('button')?.focus(); };
  const save = () => {
    const payload = { method: value.method, ...(value.method === 'embedding' ? { provider: value.provider, model: String(value.model).trim(),
      ...(value.provider === 'local' ? { url: String(value.url).trim() } : {}) } : {}) };
    controller.schedule('retrieval', { path: '/retrieval/save', revision: true, payload,
      onSuccess: () => controller.clearForm('retrieval', form.generation ?? 0),
    }, '', 0);
  };
  return <Section id="retrieval" title={t('검색')}><div ref={root}>
    <Choose label={t('검색 방식')} value={String(value.method)} change={method => patch({ method })}
      choices={[{ id: 'decision', label: t('판정기') }, { id: 'embedding', label: 'embedding' }]} />
    {value.method === 'embedding' && <>
      <Choose label={t('Embedding 공급자')} value={String(value.provider)} change={provider => patch({ provider })}
        choices={[{ id: 'gemini', label: 'Gemini' }, { id: 'local', label: t('로컬 Ollama') }]} />
      <TextInput {...feedback} label={t('모델 이름')} value={String(value.model)} onChange={model => patch({ model })} />
      {value.provider === 'local' ? <TextInput {...feedback} label={t('서버 주소')} type="url" value={String(value.url)} onChange={url => patch({ url })} /> :
        <p role="status">{snapshot.data?.judge?.google_key ? t('키 있음') : t('키 없음')}</p>}
    </>}
    <div className="settings-actions"><SmallLabelButton isDisabled={saving} onPress={() => { void cancel(); }}>{t('취소')}</SmallLabelButton><SmallLabelButton isBusy={saving} onPress={save}>{t('저장')}</SmallLabelButton></div>
    <SaveState id="retrieval" />
  </div></Section>;
}
