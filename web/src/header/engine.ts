import { t } from '../app/language';
import type { EngineState, ConsoleStore } from '../data';
import { homeEngine } from '../data';
import { roleName, stageName } from '../shell/names';
import type { Actions } from './actions';

export type Work = { stage: string; run?: number; task?: string; since?: string };
export type EngineProject = { name: string; status: string; reason?: string; observation?: { background?: Work[]; switch_waits?: Work[] } };
export function engineLabel(engine?: EngineState) {
  if (!engine || engine.error) return t('상태 확인 불가');
  if (engine.state === 'stopped') return t('엔진 꺼짐') + (engine.parent_restart_required ? ' · ' + t('엔진을 다시 켜야 합니다') : '');
  if (engine.restarting) return t('엔진 재시작 중');
  return engine.state === 'running' && engine.rebuild?.stage === 'ready' ? t('엔진 재시작 대기 중') : t('엔진 실행 중');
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
type ControlState = { pending: Pending | null; error: string };
export type EngineClock = { now: () => number; set: (fn: () => void, ms: number) => unknown; clear: (timer: unknown) => void };
const clock: EngineClock = { now: Date.now, set: (fn, ms) => setTimeout(fn, ms), clear: timer => clearTimeout(timer as ReturnType<typeof setTimeout>) };
/** HTTP is admission, only home-engine observation completes the action. */
export class EngineControl {
  private state: ControlState = { pending: null, error: '' };
  private listeners = new Set<() => void>();
  private timer: unknown;
  constructor(private store: ConsoleStore, private actions: Actions, private time = clock) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  start = () => {
    const stop = this.store.subscribe(this.observe);
    return () => { stop(); this.time.clear(this.timer); };
  };
  async request(action: string) {
    if (this.state.pending) return;
    this.publish({ pending: { action, sent: false, until: this.time.now() + 30000 }, error: '' });
    this.observe();
    try {
      const result = await this.actions.run(action);
      const pending = this.getSnapshot().pending;
      if (pending) this.publish({ ...this.state, pending: result ? { ...pending, sent: true } : null });
    } catch (failure) { this.publish({ pending: null, error: failure instanceof Error ? failure.message : String(failure) }); }
    this.observe();
  }
  private observe = () => {
    this.time.clear(this.timer); this.timer = undefined;
    const pending = this.state.pending;
    if (!pending) return;
    const engine = homeEngine(this.store.getSnapshot());
    const reached = pending.sent && engine && (pending.action === 'engine-stop' ? engine.state === 'stopped' : engine.state === 'running' && !engine.restarting);
    if (reached) { this.publish({ pending: null, error: '' }); return; }
    if (!this.store.getSnapshot().visible) return;
    const remaining = pending.until - this.time.now();
    if (remaining <= 0) { this.publish({ pending: null, error: t('엔진 상태가 아직 바뀌지 않았습니다') }); return; }
    this.timer = this.time.set(this.observe, remaining);
  };
  private publish(state: ControlState) { this.state = state; this.listeners.forEach(listener => listener()); }
}
