import { useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import { t } from '../../app/language';
import { Icon, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { ConfirmDialog } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from './contract';
import { message } from './SettingsController';
import type { SettingsData } from './types';

function keyServiceInfo(service: 'typesafe' | 'google', judge: SettingsData['judge']) {
  if (service === 'google') {
    return {
      label: t('Google API 키'),
      name: t('Google API 키'),
      hasKey: !!judge?.google_key,
      url: judge?.google_console_url,
      linkLabel: t('Google AI Studio 키 발급'),
      description: t('무료 등급에서는 보낸 내용을 Google이 제품 개선에 사용할 수 있습니다.'),
      serviceBody: { service },
    };
  }
  return {
    label: t('API 키'),
    name: t('Jev 키'),
    hasKey: !!judge?.key,
    url: judge?.console_url,
    linkLabel: t('TypeSafe 콘솔'),
    description: undefined,
    serviceBody: {},
  };
}

function isCommitEnter(event: KeyboardEvent, composing: boolean) {
  return event.key === 'Enter' && !event.repeat && !composing && !event.nativeEvent.isComposing && event.keyCode !== 229;
}

export function JudgeKey({ service }: { service: 'typesafe' | 'google' }) {
  const { controller, snapshot } = useSettings();
  const id = `key:${service}`, form = useSettingsForm(id, '');
  const pending = useRef(false), composing = useRef(false);
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [failedKey, setFailedKey] = useState('');
  const info = keyServiceInfo(service, snapshot.data?.judge);
  const save = async (raw: string, generation?: number) => {
    if (pending.current || !raw) return;
    pending.current = true; setBusy(true); setError(''); setFailedKey('');
    try {
      await controller.track(controller.api.post('/judge/key', { ...info.serviceBody, key: raw }));
      if (generation !== undefined) controller.clearForm(id, generation);
      await controller.refresh();
    } catch (failure) {
      if (generation !== undefined) controller.clearForm(id, generation);
      setFailedKey(raw);
      setError(message(failure));
    } finally { pending.current = false; setBusy(false); }
  };
  return <div className="settings-stack">
    {busy && <span role="status" aria-label={t('저장 중')} title={t('저장 중')} className="settings-saving"><Icon name="spinner" className="control-spin" /></span>}
    <TextInput label={info.label} type="password" autoComplete="off" value={form.value}
      isInvalid={!!error} aria-describedby={error ? `${id}-error` : undefined}
      onChange={value => { form.change(value); setError(''); setFailedKey(''); }}
      onCompositionStart={() => { composing.current = true; }}
      onCompositionEnd={() => { composing.current = false; }}
      onKeyDown={event => {
        if (!isCommitEnter(event, composing.current)) return;
        event.preventDefault();
        void save(form.value, form.generation);
      }}
      onBlur={() => { if (!composing.current) void save(form.value, form.generation); }}
      description={info.description} />
    {error && <p role="alert" id={`${id}-error`} className="settings-error">{error}
      {failedKey && <SmallLabelButton onPress={() => { void save(failedKey); }}>{t('다시 시도')}</SmallLabelButton>}
    </p>}
    <div className="settings-actions">
      <ConfirmDialog trigger={<IconButton label={t('키 삭제')} icon="trash" variant="danger" isDisabled={!info.hasKey || busy} />}
        title={t('삭제')} description={t('{0}를 삭제할까요? 다시 쓰려면 키를 등록해야 합니다.', info.name)} confirmLabel={t('삭제')}
        onConfirm={async () => { await controller.track(controller.api.post('/judge/delete', info.serviceBody)); await controller.refresh(); }} />
    </div>
    <p role="status">{info.hasKey ? t('키 있음') : t('키 없음')}{info.url && <> · <a href={info.url} target="_blank" rel="noopener noreferrer">{info.linkLabel}</a></>}</p>
  </div>;
}
