import { useRef } from 'react';
import type { KeyboardEvent } from 'react';
import { t } from '../../app/language';
import { IconButton, TextInput } from '../../parts/controls';
import { ConfirmDialog } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from './contract';
import { SaveState, useFieldFeedback } from './fields';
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
  const feedback = useFieldFeedback(id);
  const composing = useRef(false);
  const entry = snapshot.saves.get(id);
  const busy = entry?.phase === 'pending' || entry?.phase === 'saving';
  const info = keyServiceInfo(service, snapshot.data?.judge);

  const commit = () => {
    const draft = controller.form<string>(id);
    if (!draft) return;
    const raw = draft.value;
    if (!raw) { controller.clearForm(id); controller.cancelPending(id); return; }
    const active = controller.getSnapshot().saves.get(id);
    if ((active?.phase === 'pending' || active?.phase === 'saving') && active.payload.key === raw) {
      controller.attachForm(id, draft.generation);
      return;
    }
    controller.schedule(id, {
      path: '/judge/key',
      payload: { ...info.serviceBody, key: raw },
      revertOnError: true,
      onSuccess: (_result, formGeneration) => {
        if (formGeneration !== undefined) controller.clearForm(id, formGeneration);
        void controller.refresh();
      },
    }, '', 0);
  };

  return <div className="settings-stack">
    <TextInput {...feedback} label={info.label} type="password" autoComplete="off" value={form.value}
      onChange={value => {
        if (!value) { controller.clearForm(id); controller.cancelPending(id); return; }
        form.change(value);
      }}
      onCompositionStart={() => { composing.current = true; }}
      onCompositionEnd={() => { composing.current = false; }}
      onKeyDown={event => {
        if (!isCommitEnter(event, composing.current)) return;
        event.preventDefault();
        commit();
      }}
      onBlur={() => { if (!composing.current) commit(); }}
      description={info.description} />
    <SaveState id={id} />
    <div className="settings-actions">
      <ConfirmDialog trigger={<IconButton label={t('키 삭제')} icon="trash" variant="danger" isDisabled={!info.hasKey || busy} />}
        title={t('삭제')} description={t('{0}를 삭제할까요? 다시 쓰려면 키를 등록해야 합니다.', info.name)} confirmLabel={t('삭제')}
        onConfirm={async () => { await controller.track(controller.api.post('/judge/delete', info.serviceBody)); await controller.refresh(); }} />
    </div>
    <p role="status">{info.hasKey ? t('키 있음') : t('키 없음')}{info.url && <> · <a href={info.url} target="_blank" rel="noopener noreferrer">{info.linkLabel}</a></>}</p>
  </div>;
}
