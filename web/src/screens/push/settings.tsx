import { useEffect, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { ConfirmDialog } from '../../parts/surfaces';
import type { SettingsSection } from '../settings/contract';
import { usePush } from './PushServices';
import './push.css';

export function PushSettings() {
  const controller = usePush();
  const state = useSyncExternalStore(controller.subscribe, controller.getSnapshot, controller.getSnapshot);
  useEffect(() => { void controller.prepare(); }, [controller]);
  const disabled = !state.ready || state.busy;
  return <section className="settings-section">
    <div className="settings-section-head"><h2>{t('기기 알림')}</h2></div>
    <p role="status" aria-live="polite">{state.message}</p>
    <div className="push-actions">
      <SmallLabelButton isDisabled={disabled || state.active || state.denied} onPress={() => { void controller.enable(); }}>{t('이 기기에서 알림 받기')}</SmallLabelButton>
      <ConfirmDialog title={t('이 기기 알림 끄기')}
        description={t('이 기기의 알림을 끌까요? 다시 받으려면 이 기기에서 켜야 합니다.')} confirmLabel={t('이 기기 알림 끄기')}
        trigger={<SmallLabelButton isDisabled={disabled || !state.canDisable}>{t('이 기기 알림 끄기')}</SmallLabelButton>}
        onConfirm={controller.disable} />
      <SmallLabelButton isDisabled={disabled || !state.active} onPress={() => { void controller.test(); }}>{t('테스트 알림')}</SmallLabelButton>
    </div>
  </section>;
}
export default { id: 'push', tab: 'notify', order: 10, needsServerSettings: false, Component: PushSettings } satisfies SettingsSection;
