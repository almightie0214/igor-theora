import { t } from '../app/language';
import type { EngineState, ConsoleStore } from '../data';
import { homeEngine } from '../data';
import type { Status } from '../parts/controls';
import { roleName, stageName } from '../shell/names';
import type { Actions } from './actions';

export type Work = { stage: string; run?: number; task?: string; since?: string };
export type EngineProject = { name: string; status: string; reason?: string; observation?: { background?: Work[]; switch_waits?: Work[] } };
export function engineLabel(engine?: EngineState) {
  if (!engine || engine.error) return t('상태 확인 불가');
  if (engine.state === 'stopped') return t('엔진 꺼짐') + (engine.parent_restart_required ? ' · ' + t('엔진을 다시 켜야 합니다') : '');
  if (engine.restarting) return t('엔진 재시작 중');
  if (engine.preparing) return engine.preparing.total ? t('준비 중... {0}/{1}', engine.preparing.done, engine.preparing.total) : t('준비 중...');
  return engine.state === 'running' && engine.rebuild?.stage === 'ready' ? t('엔진 재시작 대기 중') : t('엔진 실행 중');
}
export function engineStatus(engine?: EngineState): Status {
  if (!engine || engine.error || engine.state === 'stopped') return 'pending';
  if (engine.restarting || engine.preparing) return 'warn';
  return engine.state === 'running' ? 'running' : 'pending';
}
function engineActionLabel(action: string) {
  const labels: Record<string, string> = {
    'engine-start': t('엔진 켜기'), 'engine-stop': t('엔진 끄기'),
    'ui-stop': t('UI 정지'), 'ui-restart': t('UI 재시작'),
  };
  return labels[action] ?? action;
}
export function workName(stage: string) {
  const labels: Record<string, string> = { wiki: roleName('librarian'), card_sync: t('회고 카드 동기화'), issue: t('Goal issue 사본'), build: t('빌드') };
  return labels[stage] ?? stageName(stage);
}
export function workItem(work: Work, separator = ' ') {
  return work.task ? work.task + ' ' + stageName(work.stage) : workName(work.stage) + (work.run ? separator + 'run ' + work.run : '');
}
export function engineProjects(engine?: EngineState): EngineProject[] { return engine?.projects as EngineProject[] | undefined ?? []; }
export function workingProjects(engine?: EngineState) {
  return engine?.state === 'running' && !engine.restarting && !engine.error ? engineProjects(engine).filter(project => project.status === 'running') : [];
}
type Pending = { action: string; sent: boolean; until: number };
type EngineControlNotice = { seq: number; key: string; message: string; kind: 'error' | 'info' };
type EngineControlRecovery = { seq: number; key: string };
type ControlState = {
  pending: Pending | null; pendingActions: ReadonlySet<string>;
  error: string; notice: EngineControlNotice | null; cleared: EngineControlRecovery | null;
};
export type EngineClock = { now: () => number; set: (fn: () => void, ms: number) => unknown; clear: (timer: unknown) => void };
const clock: EngineClock = { now: Date.now, set: (fn, ms) => setTimeout(fn, ms), clear: timer => clearTimeout(timer as ReturnType<typeof setTimeout>) };
const isEngineLifecycle = (action: string) => action === 'engine-start' || action === 'engine-stop';
const failureMessage = (failure: unknown) => failure instanceof Error ? failure.message : String(failure);
/** HTTP is admission, only home-engine observation completes the action. */
export class EngineControl {
  private state: ControlState = { pending: null, pendingActions: new Set(), error: '', notice: null, cleared: null };
  private listeners = new Set<() => void>();
  private timer: unknown;
  private eventSeq = 0;
  constructor(private store: ConsoleStore, private actions: Actions, private time = clock) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  start = () => {
    const stop = this.store.subscribe(this.observe);
    return () => { stop(); this.time.clear(this.timer); };
  };
  async request(action: string) {
    if (this.state.pendingActions.has(action)) return;
    const blocking = [...this.state.pendingActions][0];
    if (blocking) {
      const reason = t('{0} 진행 중에는 {1} 동작을 실행할 수 없습니다.', engineActionLabel(blocking), engineActionLabel(action));
      this.publish({ ...this.state, error: reason, notice: { seq: ++this.eventSeq, key: 'engine-conflict', message: reason, kind: 'error' } });
      return;
    }
    if (isEngineLifecycle(action)) await this.requestLifecycle(action);
    else await this.requestImmediate(action);
  }
  private async requestLifecycle(action: string) {
    this.publish({ ...this.state, pending: { action, sent: false, until: this.time.now() + 30000 }, pendingActions: new Set([action]), error: '' });
    this.observe();
    try {
      const result = await this.actions.run(action);
      const pending = this.getSnapshot().pending;
      if (pending?.action === action) {
        this.publish({ ...this.state, pending: result ? { ...pending, sent: true } : null, pendingActions: result ? new Set([action]) : new Set() });
      }
    } catch (failure) {
      const message = failureMessage(failure);
      this.publish({ ...this.state, pending: null, pendingActions: new Set(), error: message, notice: { seq: ++this.eventSeq, key: 'engine', message, kind: 'error' } });
    }
    this.observe();
  }
  private async requestImmediate(action: string) {
    this.publish({ ...this.state, pending: null, pendingActions: new Set([action]), error: '' });
    try {
      const result = await this.actions.run(action);
      this.publish({
        ...this.state, pending: null, pendingActions: new Set(), error: '',
        cleared: result ? { seq: ++this.eventSeq, key: action } : this.state.cleared,
      });
    } catch (failure) {
      const message = failureMessage(failure);
      this.publish({ ...this.state, pending: null, pendingActions: new Set(), error: message, notice: { seq: ++this.eventSeq, key: action, message, kind: 'error' } });
    }
  }
  private observe = () => {
    this.time.clear(this.timer); this.timer = undefined;
    const pending = this.state.pending;
    if (!pending) return;
    const engine = homeEngine(this.store.getSnapshot());
    const reached = pending.sent && engine && (pending.action === 'engine-stop' ? engine.state === 'stopped' : engine.state === 'running' && !engine.restarting);
    if (reached) {
      this.publish({ ...this.state, pending: null, pendingActions: new Set(), error: '', cleared: { seq: ++this.eventSeq, key: 'engine' } });
      return;
    }
    if (!this.store.getSnapshot().visible) return;
    const remaining = pending.until - this.time.now();
    if (remaining <= 0) {
      const message = t('엔진 상태가 아직 바뀌지 않았습니다');
      this.publish({ ...this.state, pending: null, pendingActions: new Set(), error: message, notice: { seq: ++this.eventSeq, key: 'engine', message, kind: 'error' } });
      return;
    }
    this.timer = this.time.set(this.observe, remaining);
  };
  private publish(state: ControlState) { this.state = state; this.listeners.forEach(listener => listener()); }
}
