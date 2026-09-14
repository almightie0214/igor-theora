import { recoverCommand } from './recovery-store.js';
const copy = value => structuredClone(value);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const identity = ref => JSON.stringify([ref.Goal, ref.Task]);
const revision = value => Number.isSafeInteger(value) && value >= 0;
export const refLabel = ref => `${ref.Goal} / ${ref.Task}`;
export function endpointLabel(endpoint) {
  return `${refLabel(endpoint.Ref)}${{ until: '까지 실행', only: '만 실행', already_complete: ' · 이미 완료' }[endpoint.Mode] ?? ' · 판정 미확인'}`;
}
export function scopeMark(preview, ref) {
  if (!preview) return '';
  const matches = item => identity(item.Ref ?? item) === identity(ref);
  if (preview.Decision.Endpoints?.some(matches)) return '종료점';
  if (preview.Decision.Reused?.some(matches)) return '✓ 완료 재사용';
  const required = preview.Decision.Required?.find(matches);
  return required ? required.Automatic ? '자동 선행' : '포함 대상' : '범위 밖';
}

// Presentation state only. Flow owns closure, CAS, durable receipts and admission.
// An uncertain response locks mutations until the exact original command replays.
export class ScopeController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, selection: { Mode: 'through_tasks', Endpoints: [] }, preview: null, active: null, control: null, progress: null, command: { state: 'idle' }, freshness: 'disconnected', previewStatus: '미리보기 전', generation: 0, busy: false, loading: false, refreshing: false });
    recoverCommand(this, 'scope');
  }
  get locked() { return this.busy || this.command.state === 'pending'; }
  async start() {
    if (this.starting || this.locked || this.loading || this.refreshing) return;
    this.starting = true;
    try {
      await this.loadPreview();
      const p = this.preview;
      if (!p) return;
      if (!p.Policy?.Revision) { this.previewStatus = '실행·예산 설정을 저장한 뒤 실행하세요.'; return; }
      if (!p.Decision.Required?.length) { this.previewStatus = '선택한 작업은 이미 완료되었습니다.'; return; }
      await this.approve();
      if (this.command.state === 'accepted') this.previewStatus = this.control?.Control.Paused
        ? '실행 범위를 저장했습니다. 일시정지를 해제하면 시작됩니다.'
        : '실행을 요청했습니다. 필요한 선행 작업부터 진행합니다.';
    } finally { this.starting = false; this.changed(); }
  }
  setSelection(selection) {
    if (same(selection, this.selection)) return;
    this.selection = copy(selection);
    this.invalidate('선택한 작업과 필요한 선행 작업을 실행합니다.');
    this.changed();
  }
  invalidate(message) {
    this.generation++;
    this.preview = null;
    this.previewStatus = message;
  }
  async loadPreview() {
    if (this.loading || this.locked) return;
    const generation = ++this.generation;
    this.preview = null;
    this.loading = true;
    this.previewStatus = '실행 범위를 확인하는 중입니다.';
    this.changed();
    try {
      const p = await this.api('/api/flow/scope/preview', { Project: this.project, Selection: copy(this.selection) });
      if (generation !== this.generation) return;
      if (p?.Decision?.Project !== this.project || !p.Selection || !revision(p.ScopeRevision) || (p.Graphs !== null && !Array.isArray(p.Graphs)) || !Array.isArray(p.CandidateDigest) || p.CandidateDigest.length !== 32 || !p.CandidateDigest.every(n => Number.isInteger(n) && n >= 0 && n <= 255) || !['add', 'replace'].includes(p.Change?.Kind)) throw new Error('미리보기 evidence 불일치');
      this.preview = copy(p);
      this.previewStatus = '포함할 작업을 확인하고 실행 범위를 승인하세요.';
    } catch (error) {
      if (generation === this.generation) this.previewStatus = `실행 준비 실패 · ${error.message} · 다시 실행하세요.`;
    } finally { this.loading = false; this.changed(); }
  }
  async refresh() {
    if (this.refreshing) { this.refreshAgain = true; return; }
    this.refreshing = true;
    this.freshness = this.active ? 'stale' : 'loading';
    this.invalidate('실행 상태를 새로 불러왔습니다. 범위를 다시 확인하세요.');
    this.changed();
    try {
      const body = { Project: this.project };
      const [active, control, progress] = await Promise.all([
        this.api('/api/flow/scope/query', body), this.api('/api/flow/control/query', body), this.api('/api/flow/scope/progress', body),
      ]);
      // These are independent owner snapshots, not a synthetic atomic projection.
      // Refuse mixed revisions; the operator may explicitly refresh after a race.
      if (active?.Project !== this.project || !revision(active.Revision) || control?.Control?.Project !== this.project || !revision(control.Control.Revision) || typeof control.Control.Paused !== 'boolean' || control.ScopeRevision !== active.Revision || progress?.Project !== this.project || progress.ScopeRevision !== active.Revision) throw new Error('owner revision 불일치');
      Object.assign(this, { active, control, progress, freshness: 'current' });
    } catch { this.freshness = this.active ? 'stale' : 'error'; }
    finally {
      this.refreshing = false;
      this.changed();
      if (this.refreshAgain) { this.refreshAgain = false; await this.refresh(); }
    }
  }
  async approve() {
    if (this.locked || !this.preview || this.loading || this.refreshing) return;
    const p = this.preview;
    await this.submit('/api/flow/scope/approve', {
      Project: this.project, CommandID: this.commandID(), Selection: copy(p.Selection),
      ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: copy(p.Graphs), PreviewDigest: copy(p.CandidateDigest),
    });
  }
  async setPaused(paused, reason) {
    if (this.locked || this.freshness !== 'current' || this.refreshing || !reason.trim()) return;
    await this.submit('/api/flow/control', {
      Project: this.project, CommandID: this.commandID(), ExpectedRevision: this.control.Control.Revision,
      ExpectedScopeRevision: this.control.ScopeRevision, Paused: paused, Reason: reason.trim(),
    });
  }
  async submit(route, payload) {
    this.command = { state: 'pending', route, payload: copy(payload), retryable: false };
    this.invalidate('요청을 제출했습니다. 다른 범위를 승인하려면 미리보기를 다시 여세요.');
    await this.send();
  }
  async retry() {
    if (!this.busy && this.command.state === 'pending' && this.command.retryable) await this.send();
  }
  async send() {
    this.busy = true;
    this.command.retryable = false;
    this.changed();
    try {
      const c = this.command, p = c.payload;
      const receipt = await this.api(c.route, copy(p));
      const scope = c.route.endsWith('/approve');
      const matches = scope
        ? receipt?.Revision === p.ExpectedScopeRevision + 1 && same(receipt.PreviewDigest, p.PreviewDigest) && same(receipt.Selection, p.Selection) && same(receipt.Graphs, p.ExpectedGraphs)
        : receipt?.Revision === p.ExpectedRevision + 1 && receipt.ScopeRevision === p.ExpectedScopeRevision && receipt.Paused === p.Paused;
      if (receipt?.Project !== this.project || receipt.CommandID !== p.CommandID || !matches) throw new Error('receipt 불일치');
      this.command = { ...c, state: 'accepted', receipt, reason: '', retryable: false };
      await this.refresh();
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved,
        reason: `${error.message}${unresolved ? ' · 원본 응답 미확인: 같은 command로 재확인하세요.' : ' · owner 재조회 / 새 미리보기 후 다시 승인하세요.'}` };
      this.freshness = this.active ? 'stale' : 'error';
    } finally { this.busy = false; this.changed(); }
  }
}
