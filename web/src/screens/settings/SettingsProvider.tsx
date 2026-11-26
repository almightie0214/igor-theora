import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { useApi, useDataSelector, useHomeEngine, usePanelRevision } from '../../data';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { SettingsContext } from './contract';
import { SettingsController, message } from './SettingsController';
import { t } from '../../app/language';
import type { SettingsTab } from './types';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';

export function SettingsProvider({ children, needsServer, tab }: { children: ReactNode; needsServer: boolean; tab: SettingsTab }) {
  const api = useApi();
  const [controller] = useState(() => new SettingsController(api));
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot, controller.getSnapshot);
  const project = useDataSelector(state => state.currentProject);
  const visible = useDataSelector(state => state.visible);
  const loginRevision = usePanelRevision(project, ['login']);
  const runsRevision = usePanelRevision(project, ['runs']);
  const observedLogin = useRef(loginRevision);
  const observedRuns = useRef(runsRevision);
  const latest = useRef({ tab, loginRevision, runsRevision });
  useLayoutEffect(() => { latest.current = { tab, loginRevision, runsRevision }; }, [tab, loginRevision, runsRevision]);
  useReloadDraft(controller.dirty, controller.flush);
  useEffect(() => () => { void controller.flush(); }, [controller]);
  useEffect(() => {
    controller.setVisible(visible && needsServer);
    if (visible && needsServer) {
      observedLogin.current = latest.current.loginRevision;
      observedRuns.current = latest.current.runsRevision;
      void controller.refresh(false, !controller.savedData() && latest.current.tab !== 'notify');
    }
    return () => controller.setVisible(false);
  }, [controller, visible, needsServer]);
  useEffect(() => {
    if (observedLogin.current === loginRevision) return;
    observedLogin.current = loginRevision;
    controller.invalidate(tab === 'accounts' && visible && needsServer);
  }, [controller, loginRevision, tab, visible, needsServer]);
  useEffect(() => {
    if (observedRuns.current === runsRevision) return;
    observedRuns.current = runsRevision;
    if (tab === 'notify') controller.invalidate(false);
  }, [controller, runsRevision, tab]);
  return <SettingsContext value={{ controller, snapshot }}>{children}</SettingsContext>;
}

export function QuotaRefresh() {
  const api = useApi(), engine = useHomeEngine();
  const entered = useRef(false), [error, setError] = useState('');
  useEffect(() => () => { entered.current = false; }, []);
  useEffect(() => {
    if (entered.current || !engine) return;
    entered.current = true;
    if (engine.state !== 'stopped') void api.post('/quota/refresh', {}).catch(failure => setError(message(failure)));
  }, [api, engine]);
  if (!error) return null;
  return <Callout kind="error">{error}<SmallLabelButton onPress={() => {
    setError(''); void api.post('/quota/refresh', {}).catch(failure => setError(message(failure)));
  }}>{t('다시 시도')}</SmallLabelButton></Callout>;
}
