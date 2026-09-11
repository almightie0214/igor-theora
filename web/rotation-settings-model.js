import { recoverCommand } from './recovery-store.js';
export const rotationModes = { continuity: '연속성 우선', sequential: '순차 분산', headroom: '여유 우선' };
const revision = n => Number.isSafeInteger(n) && n >= 0;
const validPolicy = p => p?.Provider === 'openai' && revision(p.Revision) && Object.hasOwn(rotationModes, p.Mode);

// Uncertain replies retain the original command across reload and auth renewal.
// A current snapshot alone cannot prove that our command was the writer.
export class RotationSettingsController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, policy: null, context: null, command: { state: 'idle' }, freshness: 'disconnected', busy: false, resources: null, resourceError: '', resourceBusy: false, error: '' });
    recoverCommand(this, 'rotation');
  }
  get canMutate() { return this.freshness === 'current' && this.context?.Mutations && !this.busy && this.command.state !== 'pending'; }
  async refresh() {
    if (this.busy) return;
    this.busy = true; this.freshness = 'loading'; this.error = ''; this.changed();
    try {
      const [context, policy] = await Promise.all([
        this.api('/api/settings/query', { Project: this.project }),
        this.api('/api/studio/rotation/query', { Project: this.project, Provider: 'openai', Revision: 0 }),
      ]);
      if (context?.Project !== this.project || typeof context.Mutations !== 'boolean' || !validPolicy(policy)) throw new Error('정책 owner evidence 불일치');
      Object.assign(this, { context, policy, freshness: 'current' });
    } catch { this.freshness = 'stale'; this.error = '정책 조회 실패 · 관리자 권한/연결을 확인하고 새로고침하세요.'; }
    finally { this.busy = false; this.changed(); }
    await this.loadResources();
  }
  async save(mode, expected) {
    if (!this.canMutate) return;
    if (!Object.hasOwn(rotationModes, mode) || !revision(expected) || expected !== this.policy.Revision) throw new Error('정책 validation / 초안 revision 충돌 · 최신 정책을 검토하세요.');
    this.command = { state: 'pending', payload: { Project: this.project, Command: this.commandID(), Provider: 'openai', ExpectedRevision: expected, Mode: mode }, retryable: false };
    await this.send();
  }
  async retry() { if (!this.busy && this.command.state === 'pending' && this.command.retryable) await this.send(); }
  async send() {
    this.busy = true; this.command.retryable = false; this.changed();
    let accepted = false;
    try {
      const p = this.command.payload;
      const receipt = await this.api('/api/studio/rotation', structuredClone(p));
      if (!validPolicy(receipt) || receipt.Revision !== p.ExpectedRevision + 1 || receipt.Mode !== p.Mode) throw new Error('정책 receipt 불일치');
      this.command = { ...this.command, state: 'accepted', receipt, retryable: false };
      accepted = true;
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved, reason: unresolved ? '결과 미확인 · 동일 원본 command 재확인 필요' : 'Owner 거부 · stale revision/권한/validation을 확인하고 새로고침하세요.' };
      this.freshness = 'stale';
    } finally { this.busy = false; this.changed(); }
    if (accepted) await this.refresh();
  }
  async loadResources(more = false) {
    if (this.resourceBusy || (more && !this.resources?.Studio?.Data?.More)) return;
    this.resourceBusy = true; this.resourceError = ''; this.changed();
    const after = more ? this.resources.Studio.Data.Next : 0;
    try {
      const value = await this.api('/api/resources/query', { Project: this.project, After: after, Limit: 50 });
      const data = value?.Studio?.Data;
      if (value?.Project !== this.project || value.Flow?.Status !== 'ok' || value.Studio?.Status !== 'ok' || !Array.isArray(value.Flow.Data) || !Array.isArray(data?.Entries) || !revision(data.Next) || data.Next < after || typeof data.More !== 'boolean' || (data.More && data.Next === after)) throw new Error('resource 조회 불완전');
      if (more) data.Entries = [...this.resources.Studio.Data.Entries, ...data.Entries];
      this.resources = value;
    } catch { this.resourceError = 'Resource 조회 실패 · 아래 기록은 이전 snapshot일 수 있습니다. 새로고침으로 다시 조회하세요.'; }
    finally { this.resourceBusy = false; this.changed(); }
  }
}
