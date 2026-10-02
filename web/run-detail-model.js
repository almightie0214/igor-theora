import { RunOverview } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';
import { taskStageProgress } from './task-graph-model.js';

export const workflowAttemptLabel = run => run.AttemptReference
  ? `라운드 ${run.Round} · 워크플로 시도 ${run.AttemptReference} · ${run.AttemptState === 'current' ? '현행 계보' : '이전 계보'}`
  : `개별 실행 ${run.Run}`;
const identityMismatch = message => Object.assign(Error(message), { identityMismatch: true });

export class RunDetailController {
  constructor(project, goal, task, graph, api, changed = () => {}, workflow) {
    Object.assign(this, { project, goal, task, graph, workflow, api, changed, runs: [], error: '', evidenceAvailable: false, generation: 0, disposed: false });
    this.overview = new RunOverview(this);
  }
  dispose() { this.disposed = true; this.generation++; this.overview.dispose(); }
  suspend() {
    this.suspended = true; this.reloadOverview = true; this.generation++; this.loading = false; this.backgroundLoading = false; this.overview.dispose();
  }
  get progress() {
    const goal = { Bundle: { Project: this.project, ID: this.goal, Graph: this.graph, Tasks: [{ ID: this.task, Workflow: this.workflow }] } };
    return taskStageProgress(goal, this.task, this.projection?.Flow?.Data?.Runtime);
  }
  invalidateEvidence() {
    if (this.disposed) return;
    this.generation++;
    this.loading = false;
    this.backgroundLoading = false;
    this.evidenceAvailable = false;
    this.error = 'Flow 목록이 변경되어 실행 근거를 다시 확인합니다.';
    this.changed();
  }
  async refresh(background = false) {
    if (this.disposed || this.suspended || this.loading || this.backgroundLoading) return;
    const generation = ++this.generation;
    let changedScope = false;
    this.loading = !background; this.backgroundLoading = background; this.error = ''; if (!background) this.changed();
    try {
	  const next = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100, Cursor: this.projection?.Cursor }, { isCurrent: () => generation === this.generation && !this.disposed && !this.suspended });
	  if (generation !== this.generation) return;
	  this.projection = next;
	  if (next.Flow?.Status !== 'ok') throw Error(ownerProjectionStatus('Flow', next.Flow) || 'Flow 조회 실패');
	  if (next.Flow.Stale) throw Error('Flow execution 근거가 stale입니다. 다시 조회하세요.');
	  const bundle = next.Flow?.Data?.Runtime?.Snapshot?.Bundle;
	  if (bundle?.Project !== this.project || bundle.ID !== this.goal || bundle.Graph.ID !== this.graph.ID || bundle.Graph.Revision !== this.graph.Revision) throw identityMismatch('Flow Graph revision 불일치 · 목록을 새로고침하세요.');
      const task = bundle.Tasks?.find(item => item.ID === this.task);
      const workflow = task?.Workflow;
      if (typeof workflow?.WorkflowRun !== 'string' || !workflow.WorkflowRun || !Array.isArray(workflow.Units)) throw identityMismatch('Task 수행 identity 불일치 · 목록을 새로고침하세요.');
      const fingerprint = JSON.stringify([this.project, this.goal, this.task, workflow.WorkflowRun]);
      changedScope = this.scopeFingerprint !== undefined && this.scopeFingerprint !== fingerprint;
      this.workflow = workflow; this.scopeFingerprint = fingerprint;
      this.runs = (next.Flow.Data.Runs || []).filter(run => run.Task === this.task && run.WorkflowRun === workflow.WorkflowRun);
      this.evidenceAvailable = true; this.invalidEvidence = false;
    } catch (error) { if (generation === this.generation) { this.error = error.message; this.evidenceAvailable = false; this.invalidEvidence ||= error.identityMismatch === true; } }
    finally { if (generation === this.generation) { this.loading = false; this.backgroundLoading = false; this.changed(); } }
    if (generation === this.generation && !this.error && (!this.overview.fingerprint || changedScope || this.reloadOverview)) {
      this.reloadOverview = false;
      await this.overview.load(this.scopeFingerprint, changedScope);
    }
  }
}
