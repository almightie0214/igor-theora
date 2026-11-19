import { useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import { statusName } from '../../shell/names';
import { useSettings } from './contract';
import { RawField, SaveState, Section } from './fields';
import { SettingsTime } from './CacheReport';
import { message } from './SettingsController';
import type { SettingsData } from './types';

function RetroStatus({ retro }: { retro: SettingsData['retro'] }) {
  return <>
    <p>{retro?.configured ? t('역할 설정됨') : t('역할 미설정')} · {t('다음 실행 예정: {0}', '')} <SettingsTime at={retro?.next} /></p>
    {retro?.last ? <p>{t('지난 run {0}', retro.last.id)} · <SettingsTime at={retro.last.finished_at} /> · {retro.last.trigger} · {statusName(retro.last.status)} · {t('카드 {0}개', retro.last.cards)} {retro.last.failure}</p> : <p>{t('지난 실행 없음')}</p>}
    {retro?.running && <p role="status">{t('실행 중')}</p>}
  </>;
}

export function RetroSection() {
  const { controller, snapshot } = useSettings(), retro = snapshot.data?.retro;
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [accepted, setAccepted] = useState(false);
  const every = retro?.every ?? 'off', at = retro?.at ?? '';
  const invalid = !/^([01]\d|2[0-3]):[0-5]\d$/.test(at) ? t('빈도와 시각을 확인하세요.') : '';
  const change = (frequency: string, time: string) => {
    controller.schedule('retro', { path: '/settings/retro', revision: true, payload: { retro: { every: frequency, at: time } },
      apply: (data, payload) => ({ ...data, retro: { ...data.retro, ...payload.retro as object } }),
      onSuccess: () => { void controller.refresh(); },
    }, !/^([01]\d|2[0-3]):[0-5]\d$/.test(time) ? t('빈도와 시각을 확인하세요.') : '');
  };
  const run = async () => {
    if (busy) return;
    setBusy(true); setError(''); setAccepted(false);
    try { await controller.track(controller.api.post('/retro/run', {})); setAccepted(true); await controller.refresh(); }
    catch (failure) { setError(message(failure)); }
    finally { setBusy(false); }
  };
  return <Section id="retro" title={t('자가개선')} description={t('빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.')}>
    <SelectionList label={t('빈도')} selectedKey={every} items={['off', '12h', '1d', '3d', '7d'].map(id => ({ id, label: id }))}
      onSelectionChange={key => { if (key !== null) change(String(key), at); }} />
    <RawField saveId="retro" id="retro-at" label={t('시각')} type="time" value={at} onChange={value => change(every, value)} error={invalid} />
    {!invalid && <SaveState id="retro" />}
    {accepted && !retro?.running && <p role="status">{t('{0} {1}개 중 접수 {2}', t('실행'), 1, 1)}</p>}
    <RetroStatus retro={retro} />
    {error && <Callout kind="error">{error}</Callout>}
    <SmallLabelButton isBusy={busy} onPress={() => { void run(); }}>{t('지금 한 번 실행')}</SmallLabelButton>
  </Section>;
}
