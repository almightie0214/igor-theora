import { recoverCommand } from './recovery-store.js';

const copy = value => structuredClone(value);
const sameTarget = (left, right) => left?.Kind === right?.Kind && (left?.Goal || '') === (right?.Goal || '') && (left?.Task || '') === (right?.Task || '');
const targetKey = target => `${target?.Kind || ''}\u0000${target?.Goal || ''}\u0000${target?.Task || ''}`;
const validDigest = value => Array.isArray(value) && value.length === 32 && value.every(n => Number.isInteger(n) && n >= 0 && n <= 255);

export function executionTarget(target) {
  if (target.kind === 'project') return { Kind: 'project' };
  if (target.kind === 'goal') return { Kind: 'goal', Goal: target.goal };
  return { Kind: 'task', Goal: target.goal, Task: target.task };
}

export function scopeTargetState(projection, target, controller) {
  const reason = controller?.command?.reason || '';
  if (controller?.busy || (controller?.refreshing && controller?.freshness !== 'current') || controller?.command?.state === 'pending') return { action: 'none', guidance: '현재 실행 요청의 결과를 확인하고 있습니다.' };
  if (controller?.command?.state === 'rejected' && /HTTP 40[13]|authority_required|authority_denied/.test(reason)) return { action: 'none', guidance: '실행 권한을 확인하세요.' };
  if (!projection || controller?.freshness !== 'current') return { action: 'none', guidance: 'owner 상태를 새로 확인하세요.' };
  const owner = projection.Targets?.find(item => sameTarget(item.Target, executionTarget(target)));
  if (!owner) return { action: 'none', guidance: 'owner 상태를 새로 확인하세요.' };
  const labels = {
    scope_required: '현재 대상을 시작할 수 있습니다.', preparing: '실행을 준비하고 있습니다.', running: '실행 중입니다.',
    continuation_ready: '이전 실행을 이어갈 수 있습니다.', fresh_start: '새 실행을 시작할 수 있습니다.', completed: '모든 작업이 완료되었습니다.', empty: '등록된 작업이 없습니다.',
  };
  const certainty = owner.Effects?.State === 'unconfirmed' || owner.Usage?.State === 'unconfirmed' ? ' · 이전 효과/usage 미확정' : '';
  const local = owner.Local?.State === 'termination_unknown' ? ' · 로컬 종료 확인 필요' : '';
  return { ...owner, action: owner.Action, guidance: `${labels[owner.Reason] || owner.Reason || ''}${certainty}${local}` };
}

// Presentation state only. Flow owns target identity, inventory, CAS and receipts.
// A lost response keeps the exact original command locked until explicit replay.
export class ScopeController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, projection: null, controls: new Map(), command: { state: 'idle' }, freshness: 'disconnected', busy: false, refreshing: false, initiator: null });
    recoverCommand(this, 'scope');
    if (this.command.state === 'pending' && !['/api/execution/control/start', '/api/execution/control/stop', '/api/flow/control'].includes(this.command.route)) {
      this.command = { state: 'rejected', reason: '현재 실행 제어 계약으로 다시 요청하세요.' };
    }
  }
  get locked() { return this.busy || (this.refreshing && this.freshness !== 'current') || this.command.state === 'pending'; }
  owner(target) { return this.controls.get(targetKey(executionTarget(target))); }

  async refresh(background = false) {
    if (this.refreshing) { if (background) return; this.refreshAgain = true; return; }
    this.refreshing = true;
    const foreground = !background || !this.projection;
    let notify = foreground;
    if (foreground) { this.freshness = this.projection ? 'stale' : 'loading'; this.changed(); }
    try {
      const projection = await this.api('/api/execution/control/query', { Project: this.project });
      if (projection?.Project !== this.project || !Array.isArray(projection.Targets) || projection.Pause?.Project !== this.project) throw new Error('owner projection 불일치');
      if (JSON.stringify(projection) !== JSON.stringify(this.projection)) {
        this.projection = projection;
        this.controls = new Map(projection.Targets.map(item => [targetKey(item.Target), item]));
        notify = true;
      }
	  if (this.freshness !== 'current') notify = true;
      this.freshness = 'current';
    } catch { this.freshness = this.projection ? 'stale' : 'error'; notify = true; }
    finally {
      this.refreshing = false;
      if (notify) this.changed();
      if (this.refreshAgain) { this.refreshAgain = false; await this.refresh(); }
    }
  }

  capture(target) {
    const owner = this.owner(target);
    if (this.freshness !== 'current' || !owner) return null;
    return copy({ owner, ScopeRevision: this.projection.ScopeRevision });
  }
  async start(target, mode = 'exact', approval = {}) {
    const owner = this.owner(target);
    const allowed = mode === 'through_task' ? owner?.Through : ['start', 'continue', 'fresh_start'].includes(owner?.Action);
    if (this.locked || this.freshness !== 'current' || !allowed) return;
    const shown = approval.shown || this.capture(target);
    this.initiator = copy(target);
    this.busy = true;
    this.changed();
    try {
      const request = { Project: this.project, ...executionTarget(target), Mode: mode };
      const preview = await this.api('/api/execution/control/preview', request);
      if (!sameTarget(preview?.Target, request) || !validDigest(preview?.Digest) || !Number.isSafeInteger(preview?.HoldGeneration) || !Number.isSafeInteger(preview?.ScopeRevision) || !Array.isArray(preview?.Graphs)) throw new Error('미리보기 evidence 불일치');
      if (!shown || preview.HoldGeneration !== (shown.owner.HoldGeneration ?? shown.owner.Intent?.Generation ?? 0) || preview.ScopeRevision !== shown.ScopeRevision || JSON.stringify(preview.Graphs) !== JSON.stringify(shown.owner.Graphs || [])) throw Error('표시 후 실행 경계가 바뀌었습니다');
      const latest = await this.api('/api/execution/control/query', { Project: this.project });
      const current = latest.Targets?.find(item => sameTarget(item.Target, request));
      if (latest.Project !== this.project || latest.ScopeRevision !== shown.ScopeRevision || JSON.stringify(current) !== JSON.stringify(shown.owner)) throw Error('표시 후 owner 상태가 바뀌었습니다');
      await this.submit('/api/execution/control/start', {
        ...request, CommandID: approval.commandID || this.commandID(), Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration,
        ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: copy(preview.Graphs), PreviewDigest: copy(preview.Digest),
        Reason: 'operator requested scoped start',
      });
    } catch (error) {
      this.command = { state: 'rejected', reason: `${error.message} · owner 재조회 / 새 미리보기 후 다시 승인하세요.`, errorStatus: error.status };
      this.freshness = this.projection ? 'stale' : 'error';
    } finally { this.busy = false; this.changed(); }
  }

  async stop(target) {
    const owner = this.owner(target);
    if (this.locked || this.freshness !== 'current' || owner?.Action !== 'stop') return;
    this.initiator = copy(target);
    await this.submit('/api/execution/control/stop', {
      Project: this.project, ...executionTarget(target), CommandID: this.commandID(), ExpectedGeneration: owner.Intent?.Generation || 0,
      Reason: 'operator requested scoped stop',
    });
  }

  async resumeProject() {
    if (this.locked || this.freshness !== 'current' || !this.projection?.Pause?.Paused) return;
    const owner = this.owner({ kind: 'project' });
    if (['start', 'continue', 'fresh_start'].includes(owner?.Action)) {
      await this.start({ kind: 'project' });
      if (this.command.state !== 'accepted' || this.freshness !== 'current') return;
    } else if (owner?.Action !== 'stop') return;
    if (this.projection?.Pause?.Paused) await this.togglePause();
  }

  async togglePause() {
    const pause = this.projection?.Pause;
    if (this.locked || this.freshness !== 'current' || !pause) return;
    this.initiator = { kind: 'project' };
    await this.submit('/api/flow/control', { Project: this.project, CommandID: this.commandID(), ExpectedRevision: pause.Revision, ExpectedScopeRevision: this.projection.ScopeRevision, Paused: !pause.Paused, Reason: 'operator changed Project admission pause' });
  }

  async submit(route, payload) {
    this.command = { state: 'pending', route, payload: copy(payload), retryable: false };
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
      const command = this.command;
      const receipt = await this.api(command.route, copy(command.payload));
      if (receipt?.CommandID !== command.payload.CommandID) throw new Error('receipt 불일치');
      if (command.route.endsWith('/start') && (!sameTarget(receipt.Target, command.payload) || receipt.Mode !== command.payload.Mode)) throw new Error('receipt 불일치');
      if (command.route.endsWith('/stop') && (!sameTarget(receipt.Target, command.payload) || !receipt.Active || receipt.Generation !== command.payload.ExpectedGeneration + 1)) throw new Error('receipt 불일치');
      if (command.route === '/api/flow/control' && (receipt.Project !== this.project || receipt.Paused !== command.payload.Paused || receipt.Revision !== command.payload.ExpectedRevision + 1 || receipt.ScopeRevision !== command.payload.ExpectedScopeRevision)) throw new Error('receipt 불일치');
      this.command = { ...command, state: 'accepted', receipt, reason: '', retryable: false, unresolved: false };
      await this.refresh();
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus: error.status, unresolved, retryable: unresolved,
        reason: `${error.message}${unresolved ? ' · 원본 응답 미확인: 같은 command로 재확인하세요.' : ' · owner 재조회 / 새 미리보기 후 다시 승인하세요.'}` };
      this.freshness = this.projection ? 'stale' : 'error';
    } finally { this.busy = false; this.changed(); }
  }
  authorizationRenewed() {
    if (this.command.state === 'rejected' && /HTTP 40[13]|authority_required|authority_denied/.test(this.command.reason || '')) this.command = { state: 'idle' };
    this.changed();
  }
}
