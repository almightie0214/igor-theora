import { useEffect, useRef, useSyncExternalStore } from 'react';
import type { ErrorStore, ErrorNotice } from '../../data/errors';
import type { EngineState } from '../../data/types';
import { t } from '../../app/language';
import { Callout } from './TextSurfaces';
import { useToasts } from './Toast';
import type { ToastStore } from './toast-store';

/** ErrorStore owns request ordering and recovery; this is only its presentation. */
export function AreaError({ errors }: { errors: ErrorStore }) {
  const { area } = useSyncExternalStore(errors.subscribe, errors.getSnapshot, errors.getSnapshot);
  return area && <Callout kind="error">{area.error.message}</Callout>;
}
export function ErrorToasts({ errors }: { errors: ErrorStore }) {
  const store = useToasts(), seen = useRef(new WeakSet<ErrorNotice>());
  const { notices } = useSyncExternalStore(errors.subscribe, errors.getSnapshot, errors.getSnapshot);
  useEffect(() => {
    for (const notice of notices) {
      if (seen.current.has(notice)) continue;
      seen.current.add(notice);
      store.show({ title: notice.error.message, key: notice.key, kind: 'error', onClose: () => errors.dismiss(notice) });
    }
  }, [notices, errors, store]);
  return null;
}
type EngineNoticeState = {
  error?: string; mark?: string; restarting?: boolean; state?: string; pid?: number; lastExit?: number;
};
export function engineToasts(store: ToastStore, engine: EngineState, previous?: EngineNoticeState): EngineNoticeState {
  const name = t('엔진'), say = (text: string) => name + ' · ' + text;
  if (engine.error) {
    if (previous?.error !== engine.error) store.show({ title: t('{0} · 엔진 상태 확인 실패 · {1}', name, engine.error), key: 'engine-read' });
    return { ...previous, error: engine.error };
  }
  if (previous?.error) store.closeKey('engine-read');
  const rebuild = engine.rebuild, mark = JSON.stringify(rebuild ?? null);
  const restarting = !!engine.restarting && engine.state !== 'stopped';
  updateRebuildToast(store, rebuild, mark !== previous?.mark, say);
  if (previous?.restarting !== restarting) {
    if (restarting) store.show({ title: say(t('엔진 재시작 중')), key: 'engine-restart', kind: 'info', stay: true });
    else store.closeKey('engine-restart');
  }
  if (previous) updateLifecycleToast(store, engine, previous, restarting, say);
  return { mark, restarting, state: engine.state, pid: engine.pid, lastExit: engine.last_exit };
}
function updateRebuildToast(store: ToastStore, rebuild: EngineState['rebuild'], changed: boolean, say: (text: string) => string) {
  if (!changed) return;
  if (rebuild?.stage === 'building') store.show({ title: say(t('새 바이너리 빌드 중')), key: 'rebuild', kind: 'info', stay: true });
  if (rebuild?.stage === 'failed') store.show({ title: say(t('빌드 실패 · {0} · {1}', String(rebuild.head).slice(0, 8), rebuild.error)), key: 'rebuild' });
  const old = store.getSnapshot().find(item => item.key === 'rebuild');
  if (rebuild?.stage === 'ready' || !rebuild && old?.kind !== 'error') store.closeKey('rebuild');
}
function updateLifecycleToast(store: ToastStore, engine: EngineState, previous: EngineNoticeState, restarting: boolean, say: (text: string) => string) {
  if (engine.last_exit && engine.last_exit !== 3 && engine.last_exit !== previous.lastExit) {
    store.show({ title: say(t('엔진 오류 · exit {0}', engine.last_exit)), key: 'engine-state' });
  } else if (engine.state !== previous.state) {
    store.show({ title: say(engine.state === 'stopped' ? t('엔진 꺼짐') : t('엔진 실행 중')), key: 'engine-state', kind: 'info' });
  } else if (!restarting && engine.state === 'running' && engine.pid !== previous.pid) {
    store.show({ title: say(t('엔진 교체 완료')), key: 'engine-state', kind: 'info' });
  }
}
export function EngineToasts({ engine }: { engine: EngineState }) {
  const store = useToasts(), previous = useRef<EngineNoticeState | undefined>(undefined);
  useEffect(() => { previous.current = engineToasts(store, engine, previous.current); }, [engine, store]);
  return null;
}
