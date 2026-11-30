import { createContext, useContext, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { MenuTrigger, Menu as AriaMenu, MenuItem, Text } from 'react-aria-components';
import { t, langCode } from '../app/language';
import type { EngineState } from '../data';
import { useConsoleData, useHomeEngine, useDataSelector } from '../data';
import { Button, StatusIndicator } from '../parts/controls';
import { EngineToasts, ModalDialog, SurfacePopover, useOptionalToasts } from '../parts/surfaces';
import { useActions } from './actions';
import { EngineControl, engineLabel, engineProjects, engineStatus, workingProjects, workItem, workName } from './engine';

export type SharedEngineHost = {
  control: EngineControl;
  openStopConfirm: () => void;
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

export function EngineMenu() {
  const shared = useContext(SharedEngineHostContext);
  return shared ? <EngineMenuBody control={shared.control} openStopConfirm={shared.openStopConfirm} ownsToasts={false} />
    : <StandaloneEngineMenu />;
}

function StandaloneEngineMenu() {
  const store = useConsoleData(), actions = useActions();
  const [control] = useState(() => new EngineControl(store, actions));
  const [confirm, setConfirm] = useState(false);
  useEffect(() => control.start(), [control]);
  useEngineControlToasts(control);
  return <>
    <EngineMenuBody control={control} openStopConfirm={() => setConfirm(true)} ownsToasts />
    <EngineStopConfirmDialog isOpen={confirm} onOpenChange={setConfirm}
      onConfirm={() => { setConfirm(false); void control.request('engine-stop'); }} />
  </>;
}

function EngineMenuBody({ control, openStopConfirm, ownsToasts }: {
  control: EngineControl; openStopConfirm: () => void; ownsToasts: boolean;
}) {
  const { engine, pending, label, names, readable, stopped, engineBusy, restartBusy, runEngine, runRestart } = useEngineMenuView(control, openStopConfirm);
  const onAction = (key: string | number) => {
    if (key === 'restart') { runRestart(); return; }
    runEngine();
  };
  return (
    <MenuTrigger><EngineTrigger engine={engine} label={label} names={names} ownsToasts={ownsToasts} /><SurfacePopover className="header-engine-popover">
      {!readable && <p className="header-engine-unavailable">{t('상태 확인 불가')}</p>}
      <AriaMenu className="surface-menu" aria-label={t('엔진 제어')} aria-labelledby=""
        disabledKeys={[...(engineBusy ? ['engine'] : []), ...(restartBusy ? ['restart'] : [])]}
        onAction={onAction}>
        {readable && <MenuItem id="engine" textValue={label} className="surface-item" data-danger={!stopped}>
          <Text slot="label">{pending ? label : stopped ? t('엔진 켜기') : t('엔진 끄기')}</Text>
          {stopped && <Text slot="description" className="surface-description">{t('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.')}</Text>}
        </MenuItem>}
        <MenuItem id="restart" textValue={t('UI 재시작')} className="surface-item"><Text slot="label">{t('UI 재시작')}</Text></MenuItem>
      </AriaMenu><EngineObservations engine={engine} />
    </SurfacePopover></MenuTrigger>
  );
}
function pendingLabel(action: string | undefined, engine?: EngineState) {
  if (!action) return engineLabel(engine);
  return action === 'engine-start' ? t('켜는 중…') : t('끄는 중…');
}
function EngineTrigger({ engine, label, names, ownsToasts }: { engine?: EngineState; label: string; names: string; ownsToasts: boolean }) {
  const toasts = useOptionalToasts();
  return <>{ownsToasts && engine && toasts && <EngineToasts engine={engine} />}<Button className="header-engine" aria-label={t('엔진 상태 · {0}', label + (names ? ' · ' + names : ''))}>
    <StatusIndicator status={engineStatus(engine)} label={label} />
    {names && <span className="header-engine-work">· {names}</span>}
  </Button></>;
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
