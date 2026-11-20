import { useLayoutEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { message } from '../settings/SettingsController';
import type { ProviderInfo } from './accountsModel';

/** The saved provider observation owns occupancy; a POST bridges only its next update. */
export function useCliAccounts(provider: ProviderInfo | undefined) {
  const { controller } = useSettings();
  const [accepted, setAccepted] = useState<{ base: ProviderInfo | undefined; adding: boolean } | null>(null);
  const [action, setAction] = useState<'add' | 'adopt' | 'cancel' | null>(null), [error, setError] = useState('');
  const pending = useRef(false), latest = useRef(provider);
  useLayoutEffect(() => { latest.current = provider; }, [provider]);
  const adding = accepted && accepted.base === provider ? accepted.adding : provider?.adding === true;
  const run = async (action: 'add' | 'adopt' | 'cancel') => {
    if (pending.current || !provider?.accounts) return;
    pending.current = true; setAction(action); setError('');
    try {
      await controller.track(controller.api.post(`/provider/cli/${action}`, { provider: provider.id }));
      setAccepted({ base: latest.current, adding: action === 'add' });
      // Login signals and this explicit read join in the shared settings controller.
      await controller.refresh();
    } catch (failure) { setError(message(failure)); }
    finally { pending.current = false; setAction(null); }
  };
  return { adding, busy: action !== null, action, error, run };
}

export function CliAccountNotice({ flow }: { flow: ReturnType<typeof useCliAccounts> }) {
  if (!flow.adding && !flow.error) return null;
  return <div className="accounts-cli-login">
    {flow.adding && <Callout kind="info">
      <p>{t('터미널에서 {0}를 실행해 로그인한 뒤 로그인 완료를 누르세요.', 'agy')}</p>
      <div className="accounts-cli-buttons">
        <SmallLabelButton isBusy={flow.action === 'cancel'} isDisabled={flow.busy} onPress={() => { void flow.run('cancel'); }}>{t('취소')}</SmallLabelButton>
        <SmallLabelButton isBusy={flow.action === 'adopt'} isDisabled={flow.busy} onPress={() => { void flow.run('adopt'); }}>{t('로그인 완료')}</SmallLabelButton>
      </div>
    </Callout>}
    {flow.error && <p className="accounts-error" role="alert">{flow.error}</p>}
  </div>;
}
