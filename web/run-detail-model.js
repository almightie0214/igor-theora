import { recoveryStore } from './recovery-store.js';
import { ALL_RUNS, RunOverview } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';

export class RunDetailController {
  constructor(project, goal, task, graph, api, changed = () => {}) {
    Object.assign(this, { project, goal, task, graph, api, changed, runs: [], selected: ALL_RUNS, error: '', generation: 0 });
    this.overview = new RunOverview(this);
    this.recovery = recoveryStore('run-selection', JSON.stringify([project, goal, task]));
    try { const saved = this.recovery.read(); if (saved?.selected === ALL_RUNS || /^attempt:[1-9]\d*$/.test(saved?.selected)) this.selected = saved.selected; } catch {}
    this.wakeRecovery = recoveryStore('execution-wake', JSON.stringify([project, goal, task]));
    this.wakePending = null; this.wakeMessage = ''; this.wakeBusy = false;
    try { this.wakePending = this.wakeRecovery.read()?.pending || null; }
    catch { this.wakeMessage = '이전 실행 요청 기록을 읽지 못했습니다.'; }
  }
  dispose() { this.generation++; }
  get attempts() { return [...new Set(this.runs.map(run => run.Ordinal))].sort((a, b) => a - b); }
  select(id) {
    if (id !== ALL_RUNS && !this.attempts.some(attempt => id === `attempt:${attempt}`)) return;
    this.selected = id;
    try { this.recovery.write({ selected: id }); } catch {}
    // This is a local filter. In-flight task-wide reads retain their generation.
    this.changed();
  }
  async refresh(background = false) {
    if (this.loading || this.overview.loading) return;
    const generation = ++this.generation;
    this.loading = true; this.backgroundLoading = background; this.error = ''; this.changed();
    try {
	  const next = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100, Cursor: this.projection?.Cursor });
	  if (generation !== this.generation) return;
	  this.projection = next;
	  if (next.Flow?.Status !== 'ok') throw Error(ownerProjectionStatus('Flow', next.Flow) || 'Flow 조회 실패');
	  const bundle = next.Flow?.Data?.Runtime?.Snapshot?.Bundle;
	  if (bundle?.Project !== this.project || bundle.ID !== this.goal || bundle.Graph.ID !== this.graph.ID || bundle.Graph.Revision !== this.graph.Revision) throw Error('Flow Graph revision 불일치 · 목록을 새로고침하세요.');
      this.runs = (next.Flow.Data.Runs || []).filter(run => run.Task === this.task);
    } catch (error) { if (generation === this.generation) this.error = error.message; }
    finally { if (generation === this.generation) { this.loading = false; this.changed(); } }
    if (generation === this.generation && !this.error) await this.overview.moreEvents();
  }

  // Wake asks the existing scheduler to re-observe owners. Explicit restart is
  // Task-scoped intent; neither this controller nor a displayed action chooses
  // an execution stage, a reservation, a Run identity or a larger budget.
  async wake(resumeStopped = false) {
    if (this.wakeBusy || this.wakePending) return;
    this.wakeBusy = true; this.wakeMessage = ''; this.changed();
    try {
      if (!resumeStopped) {
        await this.api('/api/development/wake', { Project: this.project, Goal: this.goal, Task: this.task });
        this.wakeMessage = '현재 실행 근거의 재확인을 요청했습니다.';
      } else {
        const projection = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100 });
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
    } catch (error) { this.wakeMessage = `실행 요청을 확인하지 못했습니다. ${error.message}`; }
    finally { this.wakeBusy = false; this.changed(); }
    await this.refresh();
  }

  async retryWake() {
    if (this.wakeBusy || !this.wakePending) return;
    this.wakeBusy = true; this.changed();
    try { await this.sendWake(); }
    finally { this.wakeBusy = false; this.changed(); }
    await this.refresh();
  }

  async sendWake() {
    const pending = this.wakePending;
    try {
      // Persist exact intent before transport. Storage errors must not dispatch
      // a command whose lost response could no longer be safely retried.
      this.wakeRecovery.write({ pending });
    } catch { this.wakeMessage = '실행 요청을 저장하지 못했습니다. 이전 요청 확인으로 다시 시도하세요.'; return; }
    try {
      const p = pending.payload;
      const receipt = await this.api('/api/development/wake', structuredClone(p));
      if (receipt?.Kind !== 'execution_wake' || receipt.Project !== p.Project || receipt.Goal !== p.Goal || receipt.Task !== p.Task || receipt.CommandID !== p.CommandID || JSON.stringify(receipt.Revision) !== JSON.stringify(p.ExpectedRevision) || receipt.ScopeRevision !== p.ExpectedScopeRevision || receipt.ControlRevision !== p.ExpectedControlRevision || !receipt.Sources?.length) throw Error('실행 요청 receipt 불일치');
      this.wakePending = null;
      this.wakeMessage = '중단한 작업의 실행 요청을 기록했습니다. 현재 승인과 종료 근거를 확인한 뒤 진행합니다.';
    } catch (error) {
      pending.unresolved = pending.unresolved || !error.definitive;
      this.wakePending = pending.unresolved ? pending : null;
      this.wakeMessage = pending.unresolved
        ? '원본 응답 미확인 · 이전 요청 확인으로 같은 실행 요청의 결과를 조회하세요.'
        : `실행 요청이 수락되지 않았습니다. ${error.message}`;
    }
    try { this.wakeRecovery.write({ pending: this.wakePending }); }
    catch { this.wakeMessage += ' 요청 기록 저장 실패 · 새로고침 후 같은 요청을 확인하세요.'; }
  }
}
