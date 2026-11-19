import { createContext, useCallback, useContext, useEffect, useEffectEvent, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { t } from '../../app/language';
import { useAddress, useNavigate } from '../../app/navigation';
import { useReload } from '../../header/ReloadBoundary';
import { installedWindowHost } from '../../shell/window-host';
import { useToasts } from '../../parts/surfaces';
import { GesturePreferences } from './preferences';
import { GestureInput } from './input';
import type { Candidate, Preview, Recording } from './input';
import type { Action } from './recognition';
import { gestureArrows } from './recognition';
import { runGesture } from './actions';
import { actionNames } from './labels';
import './gestures.css';

type Service = { preferences: GesturePreferences; record: (recording: Recording) => () => void; cancel: () => void };
const Context = createContext<Service | null>(null);
export function useGestures() {
  const value = useContext(Context);
  if (!value) throw new Error('GestureServices required');
  return value;
}
export function GestureServices({ children, preferences: supplied }: { children: ReactNode; preferences?: GesturePreferences }) {
  const [preferences] = useState(() => supplied ?? new GesturePreferences(!!installedWindowHost()));
  const input = useRef<GestureInput | null>(null);
  const [preview, paint] = useState<Preview | null>(null);
  const address = useAddress(), navigate = useNavigate(), reload = useReload(), toasts = useToasts();
  const blocked = useEffectEvent(() => reload.busy);
  const run = useEffectEvent(async (action: Action, candidate: Candidate, signal: AbortSignal) => {
    try { await runGesture(action, candidate, signal, { address, navigate, settle: reload.settle, leave: reload.leave }); }
    catch (failure) { if (!signal.aborted) toasts.show({ title: String(failure instanceof Error ? failure.message : failure), kind: 'error', key: 'gestures' }); }
  });
  useEffect(() => {
    const controller = new GestureInput(preferences, { blocked, run, paint });
    input.current = controller;
    const detach = controller.attach();
    return () => { detach(); input.current = null; };
  }, [preferences]);
  const { register } = reload;
  useEffect(() => {
    const remove = register({ settle: preferences.flush, dirty: preferences.dirty });
    const flush = () => { void preferences.flush(); };
    const events = ['theora:navigate', 'popstate', 'pagehide'];
    const hidden = () => { if (document.hidden) flush(); };
    events.forEach(name => window.addEventListener(name, flush)); document.addEventListener('visibilitychange', hidden);
    return () => {
      remove(); flush(); events.forEach(name => window.removeEventListener(name, flush)); document.removeEventListener('visibilitychange', hidden);
    };
  }, [preferences, register]);
  const record = useCallback((recording: Recording) => input.current?.record(recording) ?? (() => {}), []);
  const cancel = useCallback(() => input.current?.reset(), []);
  return <Context value={{ preferences, record, cancel }}>{children}{preview && createPortal(<Feedback preview={preview} />, document.body)}</Context>;
}
function Feedback({ preview }: { preview: Preview }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { ref.current?.showPopover?.(); }, []);
  const { stroke, action, available } = preview, last = stroke.points.at(-1)!;
  const note = !action ? t('연결된 기능 없음') : !available ? t('스크롤 대상 없음') : t('놓으면: {0}', actionNames()[action]);
  const width = Math.min(280, window.innerWidth - 16);
  return <div ref={ref} className="gesture-feedback" popover="manual"><svg aria-hidden="true">
    <polyline points={stroke.points.map(point => `${point.x},${point.y}`).join(' ')} />
    <foreignObject x={Math.max(8, Math.min(last.x + 16, window.innerWidth - width - 8))}
      y={Math.max(8, Math.min(last.y + 16, window.innerHeight - 100))} width={width} height={92}>
      <div className="gesture-feedback-note">{gestureArrows(stroke.sequence)} · {note}</div>
    </foreignObject></svg><span className="gesture-sr" role="status">{gestureArrows(stroke.sequence)} · {note}</span></div>;
}
