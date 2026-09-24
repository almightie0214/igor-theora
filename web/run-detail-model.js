import { recoveryStore } from './recovery-store.js';
import { ALL_RUNS, RunOverview } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';

export const workflowAttemptKey = run => run.AttemptReference ? `attempt:${run.AttemptReference}` : `run:${run.Run}`;
export const workflowAttemptLabel = run => run.AttemptReference
  ? `라운드 ${run.Round} · 워크플로 시도 ${run.AttemptReference} · ${run.AttemptState === 'current' ? '현행 계보' : '이전 계보'}`
  : `개별 실행 ${run.Run}`;

export class RunDetailController {
  constructor(project, goal, task, graph, api, changed = () => {}) {
    Object.assign(this, { project, goal, task, graph, api, changed, runs: [], selected: ALL_RUNS, error: '', evidenceAvailable: false, generation: 0, disposed: false });
    this.overview = new RunOverview(this);
    this.recovery = recoveryStore('run-selection', JSON.stringify([project, goal, task]));
    try { const saved = this.recovery.read(); if (saved?.selected === ALL_RUNS || typeof saved?.selected === 'string' && /^(attempt:workflow-attempt:[0-9a-f]+|run:.+)$/.test(saved.selected)) this.selected = saved.selected; } catch {}
    this.wakeRecovery = recoveryStore('execution-wake', JSON.stringify([project, goal, task]));
    this.wakePending = null; this.wakeMessage = ''; this.wakeBusy = false;
    try {
      const saved = this.wakeRecovery.read()?.pending;
      // The previous view may have disappeared after dispatch but before any response.
      this.wakePending = saved ? { ...saved, unresolved: true } : null;
    }
    catch { this.wakeMessage = '이전 실행 요청 기록을 읽지 못했습니다.'; }
  }
  dispose() { this.disposed = true; this.generation++; }
  invalidateEvidence() {
    if (this.disposed) return;
    this.generation++;
    this.loading = false;
    this.backgroundLoading = false;
    this.evidenceAvailable = false;
    this.error = 'Flow 목록이 변경되어 실행 근거를 다시 확인합니다.';
    this.changed();
    void this.refresh(true);
  }
  get attempts() {
    const attempts = new Map();
    for (const run of this.runs) {
      const key = workflowAttemptKey(run);
      if (!attempts.has(key)) attempts.set(key, { Key: key, ...run });
    }
    return [...attempts.values()];
  }
  matches(run) { return this.selected === ALL_RUNS || this.selected === workflowAttemptKey(run); }
  label(run) { return workflowAttemptLabel(run); }
  select(id) {
    if (this.disposed || id !== ALL_RUNS && !this.attempts.some(attempt => id === attempt.Key)) return;
    this.selected = id;
    try { this.recovery.write({ selected: id }); } catch {}
    // This is a local filter. In-flight task-wide reads retain their generation.
    this.changed();
  }
  async refresh(background = false) {
    if (this.disposed || this.loading || this.overview.loading) return;
    const generation = ++this.generation;
    this.loading = true; this.backgroundLoading = background; this.error = ''; this.changed();
    try {
	  const next = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100, Cursor: this.projection?.Cursor });
	  if (generation !== this.generation) return;
	  this.projection = next;
	  if (next.Flow?.Status !== 'ok') throw Error(ownerProjectionStatus('Flow', next.Flow) || 'Flow 조회 실패');
	  if (next.Flow.Stale) throw Error('Flow execution 근거가 stale입니다. 다시 조회하세요.');
	  const bundle = next.Flow?.Data?.Runtime?.Snapshot?.Bundle;
	  if (bundle?.Project !== this.project || bundle.ID !== this.goal || bundle.Graph.ID !== this.graph.ID || bundle.Graph.Revision !== this.graph.Revision) throw Error('Flow Graph revision 불일치 · 목록을 새로고침하세요.');
      this.runs = (next.Flow.Data.Runs || []).filter(run => run.Task === this.task);
      this.evidenceAvailable = true;
    } catch (error) { if (generation === this.generation) { this.error = error.message; this.evidenceAvailable = false; } }
    finally { if (generation === this.generation) { this.loading = false; this.changed(); } }
    if (generation === this.generation && !this.error) await this.overview.moreEvents();
  }

  // Wake asks the existing scheduler to re-observe owners. Explicit restart is
  // Task-scoped intent; neither this controller nor a displayed action chooses
  // an execution stage, a reservation, a Run identity or a larger budget.
  async wake(resumeStopped = false) {
    if (this.disposed || this.wakeBusy || this.wakePending) return;
    this.wakeBusy = true; this.wakeMessage = ''; this.changed();
    try {
      if (!resumeStopped) {
        await this.api('/api/development/wake', { Project: this.project, Goal: this.goal, Task: this.task });
        if (this.disposed) return;
        this.wakeMessage = '현재 실행 근거의 재확인을 요청했습니다.';
      } else {
        const projection = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100 });
        if (this.disposed) return;
        const owner = projection.Flow?.Status === 'ok' ? projection.Flow.Data : null;
        const bundle = owner?.Runtime?.Snapshot?.Bundle;
        const task = bundle?.Tasks?.find(item => item.ID === this.task);
        if (bundle?.Project !== this.project || bundle.ID !== this.goal || !task?.Graph?.Revision || !owner.Scope || !owner.Control) throw Error('현재 작업과 실행 범위를 다시 확인하세요.');
        this.wakePending = { payload: {
          Project: this.project, Goal: this.goal, Task: this.task, CommandID: crypto.randomUUID(), ResumeStopped: true,
          ExpectedRevision: structuredClone(task.Graph.Revision), ExpectedScopeRevision: owner.Scope.Revision, ExpectedControlRevision: owner.Control.Revision,
        }, unresolved: false };
        await this.sendWake();
      }
    } catch (error) { if (!this.disposed) this.wakeMessage = `실행 요청을 확인하지 못했습니다. ${error.message}`; }
    finally { if (!this.disposed) { this.wakeBusy = false; this.changed(); } }
    if (!this.disposed) await this.refresh();
  }

  async retryWake() {
    if (this.disposed || this.wakeBusy || !this.wakePending) return;
    this.wakeBusy = true; this.changed();
    try { await this.sendWake(); }
    finally { if (!this.disposed) { this.wakeBusy = false; this.changed(); } }
    if (!this.disposed) await this.refresh();
  }

  async sendWake() {
    if (this.disposed || !this.wakePending) return;
    const pending = this.wakePending;
    try {
      const saved = this.wakeRecovery.read()?.pending;
      if (saved && saved.payload?.CommandID !== pending.payload.CommandID) {
        this.adoptPendingWake(saved);
        return;
      }
      pending.unresolved ||= Boolean(saved?.unresolved);
      // Persist exact intent before transport. Storage errors must not dispatch
      // a command whose lost response could no longer be safely retried.
      this.wakeRecovery.write({ pending });
    } catch { this.wakeMessage = '실행 요청을 저장하지 못했습니다. 이전 요청 확인으로 다시 시도하세요.'; return; }
    this.wakeMessage = '실행 요청의 응답을 확인하고 있습니다.';
    this.changed();
    if (this.disposed) return;
    let next = null, message, definitivelyRejected = false;
    try {
      const p = pending.payload;
      const receipt = await this.api('/api/development/wake', structuredClone(p));
      // Polling advances generation; only disposal ends this command's UI lifetime.
      if (this.disposed) return;
      if (receipt?.Kind !== 'execution_wake' || receipt.Project !== p.Project || receipt.Goal !== p.Goal || receipt.Task !== p.Task || receipt.CommandID !== p.CommandID || JSON.stringify(receipt.Revision) !== JSON.stringify(p.ExpectedRevision) || receipt.ScopeRevision !== p.ExpectedScopeRevision || receipt.ControlRevision !== p.ExpectedControlRevision || !receipt.Sources?.length) throw Error('실행 요청 receipt 불일치');
      message = '중단한 작업의 실행 요청을 기록했습니다. 현재 승인과 종료 근거를 확인한 뒤 진행합니다.';
    } catch (error) {
      if (this.disposed) return;
      pending.unresolved = pending.unresolved || !error.definitive;
      definitivelyRejected = !pending.unresolved;
      next = pending.unresolved ? pending : null;
      message = pending.unresolved
        ? '원본 응답 미확인 · 이전 요청 확인으로 같은 실행 요청의 결과를 조회하세요.'
        : `실행 요청이 수락되지 않았습니다. ${error.message}`;
    }
    try {
      // The task journal is shared across remounts. Compare and write synchronously
      // so a completed A cannot clear or replace a newer command B.
      const saved = this.wakeRecovery.read()?.pending;
      if (saved?.payload?.CommandID !== pending.payload.CommandID) {
        this.adoptPendingWake(saved);
        return;
      }
      this.wakeRecovery.write({ pending: next });
    } catch {
      // Failed journal cleanup cannot turn a known refusal into transport uncertainty.
      this.wakePending = { ...pending, unresolved: !definitivelyRejected };
      this.wakeMessage = message + ' 요청 기록 저장 실패 · 이전 요청 확인으로 같은 요청을 확인하세요.';
      return;
    }
    this.wakePending = next;
    this.wakeMessage = message;
  }

  adoptPendingWake(saved) {
    this.wakePending = saved ? { ...saved, unresolved: true } : null;
    this.wakeMessage = '실행 요청 기록이 바뀌었습니다. 현재 요청의 응답을 확인하세요.';
  }
}
