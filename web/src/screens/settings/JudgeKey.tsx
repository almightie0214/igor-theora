import { useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton, IconButton, TextInput } from '../../parts/controls';
import { ConfirmDialog } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from './contract';
import { message } from './SettingsController';

const keyDescription = (service: string) => service === 'google' ? t('무료 등급에서는 보낸 내용을 Google이 제품 개선에 사용할 수 있습니다.') : undefined;

export function JudgeKey({ service }: { service: 'typesafe' | 'google' }) {
  const { controller, snapshot } = useSettings();
  const id = `key:${service}`, form = useSettingsForm(id, '');
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const judge = snapshot.data?.judge;
  const google = service === 'google';
  const name = google ? t('Google API 키') : t('Jev 키');
  const hasKey = google ? judge?.google_key : judge?.key;
  const url = google ? judge?.google_console_url : judge?.console_url;
  const serviceBody = google ? { service } : {};
  const save = async () => {
    if (busy) return;
    const generation = form.generation ?? 0;
    setBusy(true); setError('');
    try {
      await controller.track(controller.api.post('/judge/key', { ...serviceBody, key: form.value }));
      controller.clearForm(id, generation);
      await controller.refresh();
    } catch (failure) { setError(message(failure)); }
    finally { setBusy(false); }
  };
  return <div className="settings-stack">
    <TextInput label={google ? name : t('API 키')} type="password" autoComplete="off" value={form.value}
      error={error} onChange={value => { form.change(value); setError(''); }}
      description={keyDescription(service)} />
    <div className="settings-actions"><SmallLabelButton isDisabled={busy} onPress={() => { form.cancel(); setError(''); }}>{t('취소')}</SmallLabelButton>
      <SmallLabelButton isBusy={busy} onPress={() => { void save(); }}>{t('저장')}</SmallLabelButton>
      <ConfirmDialog trigger={<IconButton label={t('키 삭제')} icon="trash" variant="danger" isDisabled={!hasKey || busy} />}
        title={t('삭제')} description={t('{0}를 삭제할까요? 다시 쓰려면 키를 등록해야 합니다.', name)} confirmLabel={t('삭제')}
        onConfirm={async () => { await controller.track(controller.api.post('/judge/delete', serviceBody)); await controller.refresh(); }} />
    </div>
    <p role="status">{hasKey ? t('키 있음') : t('키 없음')}{url && <> · <a href={url} target="_blank" rel="noopener noreferrer">{google ? t('Google AI Studio 키 발급') : t('TypeSafe 콘솔')}</a></>}</p>
  </div>;
}
