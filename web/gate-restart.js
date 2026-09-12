import { recoveryStore } from './recovery-store.js';

// Retain the exact owner commands across response loss. Recovery never edits a
// result or chooses a larger round/token budget; Flow rechecks every admission.
export class GateRestartController {
  constructor(project, goal, task, run, api, changed = () => {}) {
    Object.assign(this, { project, goal, task, run, api, changed, busy: false, message: '', pending: null });
    this.storage = recoveryStore('gate-restart', JSON.stringify([project, goal, task, run]));
    try { this.pending = this.storage.read()?.pending || null; } catch { this.message = '복구 기록을 읽지 못했습니다.'; }
  }
  persist() { this.storage.write({ pending: this.pending }); }
  async prepare(detail) {
    const identity = { Project: this.project, Goal: this.goal, Task: this.task };
    const [state, queue] = await Promise.all([
      this.api('/api/flow/runtime/query', { Project: this.project, Goal: this.goal }),
      this.api('/api/development/integration/query', identity),
    ]);
    const task = state.Snapshot?.Bundle?.Tasks?.find(t => t.ID === this.task);
    const binding = task?.Graph?.Development?.Nodes?.find(n => n.ID === detail.Run.Node && !n.Retired);
    if (!binding || !['prepare_integration', 'structural_gate', 'review', 'publish_integration'].includes(binding.Stage) || state.Nodes?.[binding.ID]?.LatestRun !== this.run) throw Error('현재 중단된 통합 단계부터 다시 확인하세요.');
    if (detail.EffectState !== 'settled' && binding.Stage !== 'structural_gate') throw Error('이 단계의 미정산 효과는 원 실행 담당자의 확인이 필요합니다.');
    const reservation = queue.find(e => e.Round === binding.Round && e.BranchID === binding.BranchID);
    const rounds = task.Graph.Development.Policy.MaxRounds;
    if (!reservation || binding.Round >= rounds) throw Error('허용된 재시도 범위를 확인해야 합니다. 실행·예산 설정과 작업 상세를 확인하세요.');
    const id = `gate-restart-${crypto.randomUUID()}`;
    const base = { Project: this.project, Reservation: reservation.Identity, SourceRun: this.run, ExpectedRevision: task.Graph.Revision };
    this.pending = {
      confirm: detail.EffectState !== 'settled',
      settle: { ...base, CommandID: `${id}-settle` },
      reenter: { ...base, CommandID: `${id}-reenter`, BudgetReference: id, MaxRounds: rounds },
      released: false,
    };
    this.persist();
  }
  async restart(detail) {
    if (this.busy) return;
    this.busy = true; this.message = '이전 실행의 종료 근거를 확인하고 있습니다.'; this.changed();
    try {
      if (!this.pending) await this.prepare(detail);
      const p = this.pending;
      if (p.confirm) {
        const receipt = await this.api('/api/development/gate/confirm-stopped', { Project: this.project, Run: this.run });
        if (receipt.Confirmed !== true) throw Error('이전 실행의 종료 확인을 받지 못했습니다.');
        p.confirm = false; this.persist();
      }
      if (!p.released) {
        const receipt = await this.api('/api/development/integration/settle', p.settle);
        if (receipt.Reservation !== p.settle.Reservation || typeof receipt.Released !== 'boolean') throw Error('예약 정산 결과를 확인하지 못했습니다.');
        p.released = receipt.Released;
        // A known refusal is sealed too. Reassess changed owner evidence with a
        // new command next time; transport uncertainty still replays the old one.
        if (!p.released) p.settle.CommandID = `gate-reassess-${crypto.randomUUID()}`;
        this.persist();
        if (!receipt.Released || receipt.Quarantined?.length || receipt.TargetQuarantined) throw Error('아직 종료가 확인되지 않은 실행이 있습니다. 확인 후 다시 시도하세요.');
      }
      const receipt = await this.api('/api/development/integration/reenter', p.reenter);
      if (receipt.Reservation !== p.reenter.Reservation || !receipt.Prepare) throw Error('새 시도의 등록 결과를 확인하지 못했습니다.');
      this.pending = null; this.persist();
      this.message = '구현 결과를 보존하고 통합 준비부터 다시 시작했습니다.';
      this.complete = true;
    } catch (error) { this.message = `다시 시작하지 못했습니다. ${error.message}`; }
    finally { this.busy = false; this.changed(); }
  }
}
