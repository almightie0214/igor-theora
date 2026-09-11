import { recoverCommand } from './recovery-store.js';
const copy = value => structuredClone(value);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const revision = n => Number.isSafeInteger(n) && n >= 0;
const digest = d => Array.isArray(d) && d.length === 32 && d.every(n => Number.isInteger(n) && n >= 0 && n <= 255) && d.some(n => n !== 0);
const text = s => typeof s === 'string' && s.trim().length > 0;
const equalFields = (a, b) => a && Object.keys(b).every(key => ['ApprovedAt', 'ExpiresAt'].includes(key) ? new Date(a[key]).getTime() === new Date(b[key]).getTime() : same(a[key], b[key]));
// Tab-local drafts are not execution defaults. Owners retain CAS, authority,
// accounting and immutable approval evidence; a lost reply must replay exactly.
export class SettingsController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, context: null, policy: null, profiles: [], approval: null, command: { state: 'idle' }, freshness: 'disconnected', busy: false, refreshing: false, looking: false, lookupError: '' });
    recoverCommand(this, 'policy');
  }
  get canMutate() { return this.freshness === 'current' && this.context?.Mutations && !this.busy && !this.refreshing && !this.looking && this.command.state !== 'pending'; }
  async refresh() {
    if (this.refreshing || this.busy) return;
    this.refreshing = true;
    this.freshness = 'loading';
    this.changed();
    try {
      const body = { Project: this.project };
      const [context, policy, profiles] = await Promise.all([
        this.api('/api/settings/query', body), this.api('/api/flow/policy/query', body), this.api('/api/studio/profiles/query', body),
      ]);
      if (context?.Project !== this.project || !text(context.Principal) || !text(context.AuthorityRevision) || typeof context.Mutations !== 'boolean' || !context.CrewCeiling || !context.ProjectCeiling || policy?.Project !== this.project || !revision(policy.Revision) || (policy.Revision > 0 && (!text(policy.CommandID) || !digest(policy.Digest))) || !Array.isArray(profiles) || !profiles.every(p => text(p.ID) && text(p.Platform) && revision(p.Revision) && p.Revision > 0 && text(p.RiskRevision) && digest(p.RiskDigest) && text(p.RiskNotice) && text(p.Limits) && text(p.Activation))) throw new Error('설정 owner evidence 불일치');
      Object.assign(this, { context, policy, profiles, freshness: 'current' });
      if (this.approval) await this.lookupApproval(this.approval.Approval.Payload.Command);
    } catch { this.freshness = 'stale'; }
    finally { this.refreshing = false; this.changed(); }
  }
  async lookupApproval(command) {
    if (this.looking || this.busy || !text(command)) return;
    this.looking = true;
    this.lookupError = '';
    this.changed();
    try {
      const value = await this.api('/api/studio/profile/query', { Project: this.project, Command: command });
      const a = value?.Approval;
      if (!text(a?.ID) || !digest(a.Digest) || a.Payload?.Project !== this.project || a.Payload.Command !== command || !Array.isArray(value.Revocations) || !['Expired', 'PolicyStale', 'ProfileStale'].every(k => typeof value[k] === 'boolean')) throw new Error('승인 조회 evidence 불일치');
      if (this.approval?.Approval.Payload.Command === command && !same(this.approval.Approval, a)) throw new Error('원본 승인 receipt 불일치');
      this.approval = value;
    } catch { this.lookupError = '승인 조회 실패 · 이전 evidence는 현재 실행 허가가 아닙니다. Command identity와 인증을 확인하세요.'; }
    finally { this.looking = false; this.changed(); }
  }
  async lookupPolicy(value) {
    if (this.looking || this.busy || this.refreshing) return;
    const requested = Number(value);
    if (!/^\d+$/.test(value) || !revision(requested) || requested === 0) throw new Error('조회할 exact revision은 1 이상 정수여야 합니다.');
    this.looking = true;
    this.policyLookup = null;
    this.changed();
    try {
      const receipt = await this.api('/api/flow/policy/query', { Project: this.project, Revision: requested });
      if (receipt?.Project !== this.project || receipt.Revision !== requested || !text(receipt.CommandID) || !digest(receipt.Digest)) throw new Error('정책 revision evidence 불일치');
      const prior = this.command.route === '/api/flow/policy' && this.command.receipt;
      if (prior?.Revision === requested && !same(prior, receipt)) throw new Error('원본 정책 receipt 불일치');
      this.policyLookup = receipt;
    } finally { this.looking = false; this.changed(); }
  }
  async savePolicy(limits, reason, baseRevision) {
    if (!this.canMutate) return;
    if (!revision(baseRevision) || baseRevision !== this.policy.Revision) throw new Error('정책 초안 revision 충돌 · 최신 정책을 검토하고 초안을 다시 작성하세요.');
    if (!text(reason)) throw new Error('설정 변경 사유가 필요합니다.');
    await this.submit('/api/flow/policy', { Project: this.project, CommandID: this.commandID(), ExpectedRevision: baseRevision, Limits: copy(limits), Reason: reason.trim() });
  }
  async submit(route, payload) {
    this.command = { state: 'pending', route, payload: copy(payload), retryable: false };
    await this.send();
  }
  async retry() {
    if (!this.busy && !this.refreshing && !this.looking && this.command.state === 'pending' && this.command.retryable) await this.send();
  }
  async send() {
    this.busy = true;
    this.command.retryable = false;
    this.changed();
    let accepted = false;
    try {
      const c = this.command, p = c.payload;
      const receipt = await this.api(c.route, copy(p));
      if (c.route === '/api/flow/policy') {
        if (!equalFields(receipt, { Project: this.project, CommandID: p.CommandID, Revision: p.ExpectedRevision + 1, Limits: p.Limits, Reason: p.Reason }) || !digest(receipt.Digest)) throw new Error('정책 receipt 불일치');
      } else if (!text(receipt?.ID) || !digest(receipt.Digest) || !equalFields(receipt.Payload, p)) throw new Error('승인 receipt 불일치');
      this.command = { ...c, state: 'accepted', receipt, retryable: false };
      accepted = true;
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved, reason: `${error.message} · ${unresolved ? '원본 command를 재확인하세요.' : 'owner를 새로 조회한 뒤 다시 제출하세요.'}` };
      this.freshness = 'stale';
    } finally { this.busy = false; this.changed(); }
    if (accepted) {
      await this.refresh();

    }
  }
}
