import { useEffect } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton, IconToggle, TextInput } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import type { MenuOption } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from './contract';
import { SaveState, Section, useCommitHandlers, useFieldFeedback } from './fields';
import { isActiveSave } from './SettingsController';
import { JudgeCap } from './JudgeCap';
import { JudgeKey } from './JudgeKey';
import type { ModelItem, SettingsData, Values } from './types';

type JudgeForm = { mode: string; url: string; localModel: string; chatModel: string };
const samePayload = (left: Record<string, unknown>, right: Record<string, unknown>) => JSON.stringify(left) === JSON.stringify(right);
const sameActiveSave = (active: { phase: string; payload: Record<string, unknown> } | undefined, payload: Record<string, unknown>) =>
  !!active && isActiveSave(active) && samePayload(active.payload, payload);

function validServiceUrl(raw: string) {
  try {
    const parsed = new URL(raw);
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && !!parsed.hostname && !parsed.username && !parsed.password && !parsed.hash;
  } catch { return false; }
}
function judgeValidation(value: JudgeForm) {
  if (value.mode === 'local') {
    const urlError = !validServiceUrl(value.url.trim()) ? t('http:// 또는 https:// 서버 주소를 입력하세요.') : '';
    const modelError = !value.localModel.trim() ? t('모델 이름을 입력하세요.') : '';
    return { urlError, modelError, error: urlError || modelError };
  }
  if (value.mode === 'chat') {
    const colon = value.chatModel.indexOf(':');
    const valid = colon > 0 && colon < value.chatModel.length - 1;
    return { urlError: '', modelError: '', error: valid ? '' : t('채팅 모델을 선택하세요.') };
  }
  return { urlError: '', modelError: '', error: '' };
}
function exactJudgeForm(left: JudgeForm, right: JudgeForm) {
  if (left.mode !== right.mode) return false;
  if (left.mode === 'local') return left.url === right.url && left.localModel === right.localModel;
  if (left.mode === 'chat') return left.chatModel === right.chatModel;
  return true;
}
function sameJudgeForm(left: JudgeForm, right: JudgeForm) {
  if (left.mode !== right.mode) return false;
  if (left.mode === 'local') return left.url.trim() === right.url.trim() && left.localModel.trim() === right.localModel.trim();
  if (left.mode === 'chat') return left.chatModel === right.chatModel;
  return true;
}
function judgePayload(value: JudgeForm) {
  if (value.mode === 'local') return { mode: value.mode, url: value.url.trim(), model: value.localModel.trim() };
  if (value.mode === 'chat') {
    const colon = value.chatModel.indexOf(':');
    return { mode: value.mode, provider: value.chatModel.slice(0, colon), model: value.chatModel.slice(colon + 1) };
  }
  return { mode: value.mode };
}
function retrievalValidation(value: Values) {
  if (value.method !== 'embedding') return { urlError: '', modelError: '', error: '' };
  const modelError = !String(value.model ?? '').trim() ? t('모델 이름을 입력하세요.') : '';
  const urlError = value.provider === 'local' && !validServiceUrl(String(value.url ?? '').trim())
    ? t('http:// 또는 https:// 서버 주소를 입력하세요.') : '';
  return { urlError, modelError, error: modelError || urlError };
}
function exactRetrievalForm(left: Values, right: Values) {
  if (left.method !== right.method) return false;
  if (left.method !== 'embedding') return true;
  if (left.provider !== right.provider || String(left.model ?? '') !== String(right.model ?? '')) return false;
  return left.provider !== 'local' || String(left.url ?? '') === String(right.url ?? '');
}
function sameRetrievalForm(left: Values, right: Values) {
  if (left.method !== right.method) return false;
  if (left.method !== 'embedding') return true;
  if (left.provider !== right.provider || String(left.model ?? '').trim() !== String(right.model ?? '').trim()) return false;
  return left.provider !== 'local' || String(left.url ?? '').trim() === String(right.url ?? '').trim();
}
function retrievalPayload(value: Values) {
  if (value.method !== 'embedding') return { method: value.method };
  return { method: value.method, provider: value.provider, model: String(value.model ?? '').trim(),
    ...(value.provider === 'local' ? { url: String(value.url ?? '').trim() } : {}) };
}

function Choose({ label, value, choices, change }: { label: string; value: string; choices: readonly MenuOption[]; change: (value: string) => void }) {
  return <SelectionList label={label} selectedKey={value} items={choices} onSelectionChange={key => { if (key !== null) change(String(key)); }} />;
}
function ChatModel({ value, change }: { value: string; change: (value: string) => void }) {
  const { controller, snapshot } = useSettings(), models = snapshot.models;
  useEffect(() => { void controller.ensureModels(); }, [controller]);
  const catalog = models.data ?? {};
  const connected = [...new Set((snapshot.data?.accounts ?? []).filter(account => account.connected && !['agy', 'claudecode'].includes(account.provider)).map(account => account.provider))];
  const choices: MenuOption[] = [{ id: '', label: t('모델 선택') }];
  for (const provider of connected) {
    const items = Array.isArray(catalog[provider]) ? catalog[provider] as readonly ModelItem[] : [];
    for (const model of items) if (model.listed !== false) choices.push({ id: `${provider}:${model.id}`, label: model.id, description: provider });
  }
  if (value && !choices.some(item => item.id === value)) choices.push({ id: value, label: value, isDisabled: true });
  const loading = models.loading || (!models.data && !models.error);
  return <><Choose label={t('채팅 모델')} value={value} choices={choices} change={change} />
    {models.error ? <Callout kind="error">{t('조회 실패')}: {models.error}<SmallLabelButton onPress={() => { void controller.refreshModels(); }}>{t('다시 시도')}</SmallLabelButton></Callout>
      : <p role="status">{loading ? t('목록 받는 중…') : t('연결된 계정의 모델만 고를 수 있습니다.')}</p>}</>;
}
function savedJudgeForm(judge: SettingsData['judge']): JudgeForm {
  return {
    mode: judge?.mode ?? 'jev',
    url: judge?.url ?? '',
    localModel: judge?.mode === 'local' ? judge.model ?? '' : '',
    chatModel: judge?.mode === 'chat' ? `${judge.provider}:${judge.model}` : '',
  };
}
function savedRetrievalForm(retrieval: SettingsData['retrieval']): Values {
  return { method: 'decision', provider: 'gemini', model: 'gemini-embedding-001', url: '', ...retrieval };
}
function JudgeLocalFields({ value, feedback, invalid, onEdit, onCommit }: {
  value: JudgeForm; feedback: ReturnType<typeof useFieldFeedback>;
  invalid: { urlError: string; modelError: string }; onEdit: (delta: Partial<JudgeForm>) => void;
  onCommit: (source: 'enter' | 'blur') => void;
}) {
  const urlHandlers = useCommitHandlers(onCommit);
  const modelHandlers = useCommitHandlers(onCommit);
  return <>
    <TextInput {...feedback} label={t('서버 주소')} type="url" value={value.url} error={invalid.urlError || undefined}
      onChange={url => onEdit({ url })} {...urlHandlers} />
    <TextInput {...feedback} label={t('모델 이름')} value={value.localModel} error={invalid.modelError || undefined}
      onChange={localModel => onEdit({ localModel })} {...modelHandlers}
      description={t('입력이 길면 서버가 자를 수 있음(Laya 512~1,024 토큰)')} />
  </>;
}
function JudgeMethod() {
  const { controller } = useSettings();
  const feedback = useFieldFeedback('judge-settings');
  const saved = savedJudgeForm(controller.savedData()?.judge);
  const form = useSettingsForm('judge-settings', saved);
  const value = form.value, draft = controller.form<JudgeForm>('judge-settings');
  const invalid = draft ? judgeValidation(value) : { urlError: '', modelError: '', error: '' };
  const settleJudgeForm = (clearOnSuccess: boolean, formGeneration?: number) => {
    const current = controller.form<JudgeForm>('judge-settings');
    if (formGeneration === undefined || !current || current.generation !== formGeneration) return;
    if (clearOnSuccess || exactJudgeForm(current.value, savedJudgeForm(controller.savedData()?.judge))) {
      controller.clearForm('judge-settings', formGeneration);
    } else controller.markCleanForm('judge-settings', formGeneration);
  };
  const scheduleJudge = (next: JudgeForm, clearOnSuccess: boolean) => {
    controller.schedule('judge-settings', {
      path: '/judge/settings', revision: true, revertOnError: true, payload: judgePayload(next),
      onSuccess: (_result, formGeneration) => settleJudgeForm(clearOnSuccess, formGeneration),
    });
  };
  const editDraft = (delta: Partial<JudgeForm>) => {
    const next = { ...value, ...delta }, saving = controller.isSending('judge-settings');
    if (!saving && exactJudgeForm(next, saved)) { controller.cancelPending('judge-settings'); controller.clearForm('judge-settings'); return null; }
    if (!saving && sameJudgeForm(next, saved)) { controller.edit('judge-settings', next, true); controller.cancelPending('judge-settings'); return null; }
    form.change(next);
    return next;
  };
  const select = (delta: Partial<JudgeForm>) => {
    const next = editDraft(delta);
    if (!next || judgeValidation(next).error) return;
    scheduleJudge(next, true);
  };
  const commitText = (source: 'enter' | 'blur') => {
    const current = controller.form<JudgeForm>('judge-settings');
    if (!current) return;
    const next = current.value, saving = controller.isSending('judge-settings');
    if (current.clean && !saving) { if (source === 'blur') controller.clearForm('judge-settings', current.generation); return; }
    const payload = judgePayload(next);
    if (sameActiveSave(controller.getSnapshot().saves.get('judge-settings'), payload)) {
      controller.attachForm('judge-settings', current.generation);
      return;
    }
    if (judgeValidation(next).error) return;
    if (!saving && sameJudgeForm(next, saved)) {
      controller.cancelPending('judge-settings');
      if (source === 'blur' || exactJudgeForm(next, saved)) controller.clearForm('judge-settings', current.generation);
      else controller.markCleanForm('judge-settings', current.generation);
      return;
    }
    scheduleJudge(next, source === 'blur');
  };
  return <div className="settings-stack">
    <Choose label={t('판정 방식')} value={value.mode} change={mode => select({ mode })} choices={[
      { id: 'jev', label: 'Jev (TypeSafe)' }, { id: 'local', label: t('로컬 서버') },
      { id: 'chat', label: t('채팅 모델') }, { id: 'google', label: 'Google Decision' },
    ]} />
    {value.mode === 'local' && <JudgeLocalFields value={value} feedback={feedback} invalid={invalid} onEdit={editDraft} onCommit={commitText} />}
    {value.mode === 'chat' && <ChatModel value={value.chatModel} change={chatModel => select({ chatModel })} />}
    {value.mode === 'chat' && invalid.error && <p role="alert" className="settings-error">{invalid.error}</p>}
    {!invalid.error && <SaveState id="judge-settings" />}
    <div hidden={value.mode !== 'jev'}><JudgeCap /><JudgeKey service="typesafe" /></div>
  </div>;
}
export function JudgeSection() {
  const { controller, snapshot } = useSettings(), judge = snapshot.data?.judge;
  const toggle = (enabled: boolean) => {
    const savedEnabled = Boolean(controller.savedData()?.judge?.enabled);
    if (!controller.isSending('judge') && enabled === savedEnabled && controller.isProjected('judge')) {
      controller.cancelPending('judge');
      return;
    }
    controller.schedule('judge', {
      path: '/judge/enabled', payload: { enabled }, revertOnError: true,
      apply: (data, payload) => ({ ...data, judge: { ...data.judge, enabled: Boolean(payload.enabled) } }),
      onSuccess: () => { void controller.refresh(); },
    });
  };
  const status = !judge?.enabled ? t('꺼짐') : judge.ready ? t('사용 중') : judge.mode === 'chat' ? t('계정 없음') : t('키 없음');
  return <>
    <Section id="judge" title={t('판정')} description={t('사용 안 함은 켜기·끄기로 바꿉니다. 다시 켜면 저장된 방식을 씁니다.')}
      actions={<IconToggle label={t('판정 사용')} icon="power" isSelected={!!judge?.enabled} onChange={toggle} />}>
      <SaveState id="judge" /><p role="status">{status}</p>
      {!!judge?.unused?.length && <><p>{t('판정을 쓰지 않는 기능')}</p><ul>{judge.unused.map(id => <li key={id}>{t(`judge.unused.${id}`)}</li>)}</ul></>}
      <JudgeMethod />
    </Section>
    <Section id="google-key" title={t('Google API 키')}>
      <JudgeKey service="google" />
    </Section>
  </>;
}
export function RetrievalSection() {
  const { controller, snapshot } = useSettings();
  const feedback = useFieldFeedback('retrieval');
  const saved = savedRetrievalForm(controller.savedData()?.retrieval);
  const form = useSettingsForm<Values>('retrieval', saved);
  const value = form.value, draft = controller.form<Values>('retrieval');
  const invalid = draft ? retrievalValidation(value) : { urlError: '', modelError: '', error: '' };
  const settleRetrievalForm = (clearOnSuccess: boolean, formGeneration?: number) => {
    const current = controller.form<Values>('retrieval');
    if (formGeneration === undefined || !current || current.generation !== formGeneration) return;
    if (clearOnSuccess || exactRetrievalForm(current.value, savedRetrievalForm(controller.savedData()?.retrieval))) {
      controller.clearForm('retrieval', formGeneration);
    } else controller.markCleanForm('retrieval', formGeneration);
  };
  const scheduleRetrieval = (next: Values, clearOnSuccess: boolean) => {
    controller.schedule('retrieval', {
      path: '/retrieval/save', revision: true, revertOnError: true, payload: retrievalPayload(next),
      onSuccess: (_result, formGeneration) => settleRetrievalForm(clearOnSuccess, formGeneration),
    });
  };
  const editDraft = (delta: Values) => {
    const next = { ...value, ...delta }, saving = controller.isSending('retrieval');
    if (!saving && exactRetrievalForm(next, saved)) { controller.cancelPending('retrieval'); controller.clearForm('retrieval'); return null; }
    if (!saving && sameRetrievalForm(next, saved)) { controller.edit('retrieval', next, true); controller.cancelPending('retrieval'); return null; }
    form.change(next);
    return next;
  };
  const select = (delta: Values) => {
    const next = editDraft(delta);
    if (!next || retrievalValidation(next).error) return;
    scheduleRetrieval(next, true);
  };
  const commitText = (source: 'enter' | 'blur') => {
    const current = controller.form<Values>('retrieval');
    if (!current) return;
    const next = current.value, saving = controller.isSending('retrieval');
    if (current.clean && !saving) { if (source === 'blur') controller.clearForm('retrieval', current.generation); return; }
    const payload = retrievalPayload(next);
    if (sameActiveSave(controller.getSnapshot().saves.get('retrieval'), payload)) {
      controller.attachForm('retrieval', current.generation);
      return;
    }
    if (retrievalValidation(next).error) return;
    if (!saving && sameRetrievalForm(next, saved)) {
      controller.cancelPending('retrieval');
      if (source === 'blur' || exactRetrievalForm(next, saved)) controller.clearForm('retrieval', current.generation);
      else controller.markCleanForm('retrieval', current.generation);
      return;
    }
    scheduleRetrieval(next, source === 'blur');
  };
  const modelHandlers = useCommitHandlers(commitText);
  const urlHandlers = useCommitHandlers(commitText);
  return <Section id="retrieval" title={t('검색')}><div className="settings-stack">
    <Choose label={t('검색 방식')} value={String(value.method)} change={method => select({ method })}
      choices={[{ id: 'decision', label: t('판정기') }, { id: 'embedding', label: 'embedding' }]} />
    {value.method === 'embedding' && <>
      <Choose label={t('Embedding 공급자')} value={String(value.provider)} change={provider => select({ provider })}
        choices={[{ id: 'gemini', label: 'Gemini' }, { id: 'local', label: t('로컬 Ollama') }]} />
      <TextInput {...feedback} label={t('모델 이름')} value={String(value.model)} error={invalid.modelError || undefined}
        onChange={model => editDraft({ model })} {...modelHandlers} />
      {value.provider === 'local' ? <TextInput {...feedback} label={t('서버 주소')} type="url" value={String(value.url)} error={invalid.urlError || undefined}
        onChange={url => editDraft({ url })} {...urlHandlers} /> :
        <p role="status">{snapshot.data?.judge?.google_key ? t('키 있음') : t('키 없음')}</p>}
    </>}
    {!invalid.error && <SaveState id="retrieval" />}
  </div></Section>;
}
