import { createContext, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { t, langCode } from '../app/language';
import type { EngineState } from '../data';
import { useHomeEngine, useDataSelector } from '../data';
import { Button } from '../parts/controls';
import { ModalDialog, useOptionalToasts } from '../parts/surfaces';
import { EngineControl, engineLabel, engineProjects, workingProjects, workItem, workName } from './engine';

export type SharedEngineHost = {
  control: EngineControl;
  openStopConfirm: () => void;
  openDetails: () => void;
};
export const SharedEngineHostContext = createContext<SharedEngineHost | null>(null);

export function useEngineControlToasts(control: EngineControl) {
  const toasts = useOptionalToasts();
  const { notice, cleared } = useSyncExternalStore(control.subscribe, control.getSnapshot, control.getSnapshot);
  const shownNotice = useRef(0), shownCleared = useRef(0);
  useEffect(() => {
    if (!toasts) return;
    const applyNotice = () => {
      if (!notice || notice.seq === shownNotice.current) return;
      shownNotice.current = notice.seq;
      toasts.show({ title: notice.message, key: notice.key, kind: notice.kind });
    };
    const applyCleared = () => {
      if (!cleared || cleared.seq === shownCleared.current) return;
      shownCleared.current = cleared.seq;
      toasts.closeKey(cleared.key);
    };
    if (cleared && notice && cleared.seq < notice.seq) { applyCleared(); applyNotice(); }
    else { applyNotice(); applyCleared(); }
  }, [notice, cleared, toasts]);
}

export function useEngineMenuView(control: EngineControl, openStopConfirm: () => void) {
  const engine = useHomeEngine();
  const { pending, pendingActions } = useSyncExternalStore(control.subscribe, control.getSnapshot, control.getSnapshot);
  const names = pending ? '' : [...new Set(workingProjects(engine).flatMap(project => (project.observation?.background ?? []).map(work => workName(work.stage))))].join(', ');
  const label = pendingLabel(pending?.action, engine);
  const readable = Boolean(engine && !engine.error), stopped = engine?.state === 'stopped';
  const engineBusy = pendingActions.has('engine-start') || pendingActions.has('engine-stop');
  const restartBusy = pendingActions.has('ui-restart');
  const runEngine = () => {
    if (stopped) { void control.request('engine-start'); return; }
    if (pendingActions.size) { void control.request('engine-stop'); return; }
    openStopConfirm();
  };
  const runRestart = () => { void control.request('ui-restart'); };
  return { engine, pending, label, names, readable, stopped, engineBusy, restartBusy, runEngine, runRestart };
}

export function EngineStopConfirmDialog({ isOpen, onOpenChange, onConfirm }: {
  isOpen: boolean; onOpenChange: (open: boolean) => void; onConfirm: () => void;
}) {
  return (
    <ModalDialog isOpen={isOpen} onOpenChange={onOpenChange} title={t('엔진 끄기')}
      description={t('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.')}
      footer={<><Button autoFocus onPress={() => onOpenChange(false)}>{t('취소')}</Button>
        <Button variant="dangerConfirm" onPress={onConfirm}>{t('엔진 끄기')}</Button></>}>{null}</ModalDialog>
  );
}

function pendingLabel(action: string | undefined, engine?: EngineState) {
  if (!action) return engineLabel(engine);
  return action === 'engine-start' ? t('켜는 중…') : t('끄는 중…');
}
export function EngineObservations({ engine }: { engine?: EngineState }) {
  const multiple = engineProjects(engine).length > 1;
  return <div className="header-engine-observation">
    {engine && <p>{engine.error || `revision ${engine.revision} · UI ${engine.ui_revision} · restarts ${engine.restarts} · last exit ${engine.last_exit} · pid ${engine.pid ?? '—'}`}</p>}
    {workingProjects(engine).map((project, i) => <div key={i}>
      {(project.observation?.background ?? []).map((work, j) => <p key={j}>{multiple && project.name + ' · '}{workItem(work, ' · ')}{work.since && <> · <WorkTime since={work.since} /></>}</p>)}
      {engine?.rebuild?.stage === 'ready' && !!project.observation?.switch_waits?.length && <p>{multiple && project.name + ' · '}{t('교체 대기 · {0} 기다리는 중', project.observation.switch_waits.map(work => workItem(work)).join(', '))}</p>}
    </div>)}
    {engineProjects(engine).filter(project => project.status !== 'running').map((project, i) => <p key={i}>{project.name} · {project.status === 'leaving' ? t('내보내는 중') : t('맡지 못함')} · {project.reason}</p>)}
  </div>;
}
function WorkTime({ since }: { since: string }) {
  const visible = useDataSelector(state => state.visible);
  const [now, setNow] = useState(Date.now), [expanded, setExpanded] = useState(false);
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(timer);
  }, [visible]);
  const at = Date.parse(since);
  if (!Number.isFinite(at) || since.startsWith('0001')) return t('관측 없음');
  const relative = new Intl.RelativeTimeFormat(langCode, { numeric: 'auto' }).format(Math.trunc((at - now) / 60000), 'minute');
  return <Button className="header-work-time" aria-expanded={expanded} onPress={() => setExpanded(!expanded)}>
    <time dateTime={since}>{expanded ? new Date(at).toLocaleString(langCode) : relative}</time>
  </Button>;
}
