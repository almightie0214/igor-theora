import { useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import { statusName } from '../../shell/names';
import { useSettings, useSettingsForm } from './contract';
import { RawField, SaveState, Section, useCommitHandlers } from './fields';
import { SettingsTime } from './CacheReport';
import { isActiveSave, message } from './SettingsController';
import type { SettingsData } from './types';

type RetroForm = { every: string; at: string };
const retroTimeError = (time: string) => !/^([01]\d|2[0-3]):[0-5]\d$/.test(time) ? t('빈도와 시각을 확인하세요.') : '';
const sameRetro = (left: Partial<RetroForm> | undefined, right: RetroForm) => left?.every === right.every && left?.at === right.at;

function RetroStatus({ retro }: { retro: SettingsData['retro'] }) {
  return <>
    <p>{retro?.configured ? t('역할 설정됨') : t('역할 미설정')} · {t('다음 실행 예정: {0}', '')} <SettingsTime at={retro?.next} /></p>
    {retro?.last ? <p>{t('지난 run {0}', retro.last.id)} · <SettingsTime at={retro.last.finished_at} /> · {retro.last.trigger} · {statusName(retro.last.status)} · {t('카드 {0}개', retro.last.cards)} {retro.last.failure}</p> : <p>{t('지난 실행 없음')}</p>}
    {retro?.running && <p role="status">{t('실행 중')}</p>}
  </>;
}

export function RetroSection() {
  const { controller, snapshot } = useSettings(), retro = snapshot.data?.retro;
  const savedRetro = controller.savedData()?.retro ?? retro;
  const saved: RetroForm = { every: savedRetro?.every ?? 'off', at: savedRetro?.at ?? '' };
  const form = useSettingsForm<RetroForm>('retro', saved);
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [accepted, setAccepted] = useState(false);
  const value = form.value;
  const invalid = retroTimeError(value.at);

  const scheduleRetro = (next: RetroForm) => {
    controller.schedule('retro', {
      path: '/settings/retro', revision: true, revertOnError: true, payload: { retro: next },
      apply: (data, payload) => ({ ...data, retro: { ...data.retro, ...payload.retro as object } }),
      onSuccess: (_result, formGeneration) => {
        if (formGeneration !== undefined) controller.clearForm('retro', formGeneration);
        void controller.refresh();
      },
    });
  };
  const selectFrequency = (every: string) => {
    const next = { every, at: value.at }, sending = controller.isSending('retro');
    if (!sending && next.every === saved.every && next.at === saved.at) { controller.cancelPending('retro'); controller.clearForm('retro'); return; }
    form.change(next);
    if (retroTimeError(next.at)) return;
    scheduleRetro(next);
  };
  const editTime = (at: string) => {
    const next = { every: value.every, at }, sending = controller.isSending('retro');
    if (!sending && next.every === saved.every && next.at === saved.at) { controller.cancelPending('retro'); controller.clearForm('retro'); return; }
    form.change(next);
  };
  const commitTime = () => {
    const draft = controller.form<RetroForm>('retro');
    if (!draft) return;
    const next = draft.value, sending = controller.isSending('retro');
    const active = controller.getSnapshot().saves.get('retro');
    const activeRetro = active?.payload.retro as Partial<RetroForm> | undefined;
    if (isActiveSave(active) && sameRetro(activeRetro, next)) {
      controller.attachForm('retro', draft.generation);
      return;
    }
    if (retroTimeError(next.at)) return;
    if (!sending && sameRetro(next, saved)) { controller.cancelPending('retro'); controller.clearForm('retro'); return; }
    scheduleRetro(next);
  };
  const timeHandlers = useCommitHandlers(() => commitTime());
  const run = async () => {
    if (busy) return;
    setBusy(true); setError(''); setAccepted(false);
    try { await controller.track(controller.api.post('/retro/run', {})); setAccepted(true); await controller.refresh(); }
    catch (failure) { setError(message(failure)); }
    finally { setBusy(false); }
  };
  return <Section id="retro" title={t('자가개선')} description={t('빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.')}>
    <SelectionList label={t('빈도')} selectedKey={value.every} items={['off', '12h', '1d', '3d', '7d'].map(id => ({ id, label: id }))}
      onSelectionChange={key => { if (key !== null) selectFrequency(String(key)); }} />
    <RawField saveId="retro" id="retro-at" label={t('시각')} type="time" value={value.at} onChange={editTime} {...timeHandlers} error={invalid} />
    {!invalid && <SaveState id="retro" />}
    {accepted && !retro?.running && <p role="status">{t('{0} {1}개 중 접수 {2}', t('실행'), 1, 1)}</p>}
    <RetroStatus retro={retro} />
    {error && <Callout kind="error">{error}</Callout>}
    <SmallLabelButton isBusy={busy} onPress={() => { void run(); }}>{t('지금 한 번 실행')}</SmallLabelButton>
  </Section>;
}
