import { t } from '../../app/language';
import type { ApiClient } from '../../data/api';
import { ApiError } from '../../data/errors';
import type {
  CommandResult, ExecutionAction, ExecutionControl, ExecutionDecoration, ExecutionTarget,
  GroupResult, LatestTarget, TaskTarget,
} from './types';

type Pending = { action: ExecutionAction; reply: number | null };
const scope = (target: ExecutionTarget) => target.execution_scope ?? 'task';
export const executionKey = (target: ExecutionTarget) => JSON.stringify([
  target.project, target.goal ?? '', scope(target), scope(target) === 'task' ? target.id : '',
]);
const notSent = (): CommandResult => ({ sent: false, accepted: null, generation: null, error: null });
const generationOf = (value: unknown): number | null => Number.isSafeInteger(value) ? value as number : null;
const errorOf = (value: unknown) => value instanceof Error ? value : new Error(String(value));

/** One instance per console data context, shared by all execution surfaces. Replies
 * acknowledge intent only. They never supply rows or trigger a follow-up read. */
export class ExecutionController {
  private pending = new Map<string, Pending>();
  private errors = new Map<string, string>();
  private generations = new Map<string, number>();
  private queues = new Map<string, Promise<unknown>>();
  private reserved = new Map<string, Pending>();
  private listeners = new Set<() => void>();
  private revision = 0;
  constructor(private api: ApiClient) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  getSnapshot = () => this.revision;
  private publish() { this.revision++; this.listeners.forEach(listener => listener()); }

  accept(source: string, control?: ExecutionControl) {
    if (!control?.available) return true;
    const generation = generationOf(control.generation);
    if (generation === null || generation < (this.generations.get(source) ?? 0)) return false;
    this.generations.set(source, generation);
    return true;
  }
  observe(view: { project: string; execution?: ExecutionControl }) { return this.accept(view.project, view.execution); }
  private waiting(target: ExecutionTarget): ExecutionAction | '' {
    const entry = this.pending.get(executionKey(target));
    if (!entry) return '';
    if (entry.reply === null) return entry.action;
    const row = generationOf(target.execution?.generation ?? target.execution_control?.generation);
    return row !== null && row >= entry.reply ? '' : entry.action;
  }
  decorate<T extends ExecutionTarget>(target: T): T & ExecutionDecoration {
    const key = executionKey(target);
    const action = this.waiting(target) || this.reserved.get(key)?.action || '';
    return { ...target, execution_pending: action, execution_busy: !!action, execution_error: this.errors.get(key) ?? '', execution_key: key };
  }
  private reply(source: string, status: number, body: unknown): CommandResult {
    const unknown = (message: string): CommandResult => ({ sent: true, accepted: null, generation: null, error: new Error(message) });
    if (!body || typeof body !== 'object') return unknown(t('명령 접수를 확인할 수 없습니다.'));
    const result = body as Record<string, unknown>;
    const cause = String(result.error || result.state_error || (status >= 400 ? status : ''));
    if (result.project !== undefined && result.project !== source) return unknown(t('명령 출처가 일치하지 않습니다.'));
    if (result.project !== source) return unknown(cause || t('명령 접수를 확인할 수 없습니다.'));
    const generation = generationOf(result.generation);
    if (generation !== null) this.generations.set(source, Math.max(this.generations.get(source) ?? 0, generation));
    return this.intent(result, cause, generation);
  }
  private intent(result: Record<string, unknown>, cause: string, generation: number | null): CommandResult {
    if (result.accepted === true) {
      const reason = cause || (generation !== null && result.control ? '' : t('명령 출처의 실행 상태를 확인할 수 없습니다.'));
      return { sent: true, accepted: true, generation, error: reason ? new Error(reason) : null };
    }
    if (result.accepted === false) return { sent: true, accepted: false, generation: null, error: new Error(cause || t('요청이 거부되었습니다.')) };
    return { sent: true, accepted: null, generation: null, error: new Error(cause || t('명령 접수를 확인할 수 없습니다.')) };
  }
  private body(target: ExecutionTarget, action: ExecutionAction) {
    const project = target.project, expected_generation = this.generations.get(project);
    if (scope(target) === 'priority') return { project, goals: target.goals, expected_generation };
    const targetScope = scope(target);
    const selection = targetScope === 'tasks' ? { targets: target.targets } : {
      target: targetScope === 'project' ? '' : targetScope === 'goal' ? target.goal : `${target.goal}/${target.id}`,
    };
    return { project, scope: targetScope, action, ...selection, expected_generation,
      ...(action === 'auto' ? { enabled: !target.execution_control?.auto_start } : {}) };
  }
  private async send(target: ExecutionTarget, action: ExecutionAction, entries: Map<string, Pending>) {
    let result: CommandResult;
    try {
      const reply = await this.api.post('/execution' + (scope(target) === 'priority' ? '/priority' : ''), this.body(target, action), { project: target.project });
      result = this.reply(target.project, reply.status, reply);
    } catch (error) {
      result = error instanceof ApiError && error.status ? this.reply(target.project, error.status, error.body) :
        { sent: true, accepted: null, generation: null, error: errorOf(error) };
    }
    for (const [key, entry] of entries) {
      if (this.pending.get(key) !== entry) continue;
      if (scope(target) !== 'priority' && result.accepted === true && result.generation !== null) entry.reply = result.generation;
      else this.pending.delete(key);
      if (result.error) this.errors.set(key, result.error.message);
    }
    this.publish();
    return result;
  }
  private async dispatch<T>(source: string, send: () => Promise<T>): Promise<T> {
    const request = (this.queues.get(source) ?? Promise.resolve()).then(send);
    this.queues.set(source, request);
    try { return await request; }
    finally { if (this.queues.get(source) === request) this.queues.delete(source); }
  }
  async command(target: ExecutionTarget, action: ExecutionAction): Promise<CommandResult> {
    const key = executionKey(target);
    if (this.waiting(target) || this.reserved.has(key) || !target.execution_control?.available) return notSent();
    const fixed = { ...target, execution_control: { ...target.execution_control },
      targets: target.targets && [...target.targets], goals: target.goals && [...target.goals] };
    this.accept(target.project, target.execution_control);
    const entry = { action, reply: null };
    this.pending.set(key, entry); this.errors.delete(key); this.publish();
    return this.dispatch(target.project, () => this.send(fixed, action, new Map([[key, entry]])));
  }
  priority(project: string, goals: readonly string[], control: ExecutionControl) {
    return this.command({ project, goals, execution_scope: 'priority', execution_control: control }, 'priority');
  }
  private blocked(refs: readonly TaskTarget[], latest: LatestTarget) {
    for (const ref of refs) {
      const target = latest(ref);
      const reason = !target ? t('대상을 찾을 수 없습니다.') : !target.execution_control?.available ? t('실행 제어를 사용할 수 없습니다.') :
        target.execution?.stopping ? t('일시정지 확인을 기다리는 중입니다.') : this.waiting(target) ? t('이미 진행 중인 요청이 있습니다.') : '';
      if (reason) return { ref, reason };
    }
  }
  private async sendGroup(refs: TaskTarget[], action: 'start' | 'stop', latest: LatestTarget, outcome: GroupResult) {
    const blocked = this.blocked(refs, latest);
    if (blocked) { this.failGroup(outcome, blocked.ref, blocked.reason, null); return notSent(); }
    const entries = new Map<string, Pending>();
    for (const ref of refs) {
      this.accept(ref.project, latest(ref)?.execution_control);
      const entry = { action, reply: null };
      this.pending.set(executionKey(ref), entry); entries.set(executionKey(ref), entry);
    }
    this.publish();
    return this.send({ project: refs[0].project, execution_scope: 'tasks', targets: refs.map(ref => `${ref.goal}/${ref.id}`) }, action, entries);
  }
  private failGroup(outcome: GroupResult, ref: TaskTarget, reason: string, accepted: boolean | null) {
    outcome.failed = { project: ref.project, target: `${ref.goal}/${ref.id}`, reason, accepted };
    return outcome;
  }
  async commandGroup(targets: readonly TaskTarget[], action: 'start' | 'stop', latest: LatestTarget): Promise<GroupResult> {
    const fixed = targets.map(ref => ({ project: ref.project, goal: ref.goal, id: ref.id, seq: ref.seq ?? 0 }))
      .sort((a, b) => a.project.localeCompare(b.project) || a.seq - b.seq || a.goal.localeCompare(b.goal) || a.id.localeCompare(b.id));
    const outcome: GroupResult = { total: fixed.length, sent: 0, accepted: 0, refused: 0, unconfirmed: 0, unsent: fixed.length, failed: null };
    if (!fixed.length) return outcome;
    const clash = fixed.find(ref => this.reserved.has(executionKey(ref)));
    if (clash) return this.failGroup(outcome, clash, t('이미 진행 중인 일괄 요청이 있습니다.'), null);
    const owner: Pending = { action, reply: null };
    fixed.forEach(ref => this.reserved.set(executionKey(ref), owner));
    try {
      const blocked = this.blocked(fixed, latest);
      if (blocked) return this.failGroup(outcome, blocked.ref, blocked.reason, null);
      const groups = new Map<string, typeof fixed>();
      for (const ref of fixed) {
        const group = groups.get(ref.project) ?? [];
        group.push(ref); groups.set(ref.project, group);
      }
      fixed.forEach(ref => this.errors.delete(executionKey(ref))); this.publish();
      for (const [source, refs] of groups) {
        const result = await this.dispatch(source, () => this.sendGroup(refs, action, latest, outcome));
        if (!result.sent) return outcome;
        outcome.sent += refs.length; outcome.unsent -= refs.length;
        if (result.accepted === true) outcome.accepted += refs.length;
        else if (result.accepted === false) outcome.refused += refs.length;
        else outcome.unconfirmed += refs.length;
        if (result.accepted !== true || result.error) return this.failGroup(outcome, refs[0], result.error?.message ?? t('요청을 접수하지 못했습니다.'), result.accepted);
      }
      return outcome;
    } finally {
      fixed.forEach(ref => { if (this.reserved.get(executionKey(ref)) === owner) this.reserved.delete(executionKey(ref)); });
      this.publish();
    }
  }
}
