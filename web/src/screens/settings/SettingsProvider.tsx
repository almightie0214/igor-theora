import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { useApi, useDataSelector, useHomeEngine, usePanelRevision } from '../../data';
import { useReload } from '../../header/ReloadBoundary';
import { SettingsContext } from './contract';
import { SettingsController, message } from './SettingsController';
import { t } from '../../app/language';
import type { SettingsTab } from './types';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';

export function SettingsProvider({ children, needsServer, tab }: { children: ReactNode; needsServer: boolean; tab: SettingsTab }) {
  const api = useApi(), { register } = useReload();
  const [controller] = useState(() => new SettingsController(api));
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot, controller.getSnapshot);
  const project = useDataSelector(state => state.currentProject);
  const visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, tab === 'notify' ? ['login', 'runs'] : ['login']);
  const observed = useRef(revision);
  useEffect(() => {
    const remove = register({ settle: controller.flush, dirty: controller.dirty });
    return () => { remove(); void controller.flush(); };
  }, [register, controller]);
  useEffect(() => {
    controller.setVisible(visible && needsServer);
    if (visible && needsServer) void controller.refresh(false, !controller.savedData());
    return () => controller.setVisible(false);
  }, [controller, visible, needsServer]);
  useEffect(() => {
    if (observed.current === revision) return;
    observed.current = revision;
    controller.invalidate();
  }, [controller, revision]);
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
