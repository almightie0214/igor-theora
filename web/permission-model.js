import { recoveryStore, storageMessage } from './recovery-store.js';
const copy = value => structuredClone(value);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
export class PermissionController {
  constructor(project, api, changed, recoveryKey = 'permission') {
    Object.assign(this, { project, api, changed, targets: [], statuses: new Map(), preview: null, pending: null, busy: false, current: false, mutable: false, message: '', generation: 0 });
    this.recovery = recoveryStore(recoveryKey, project);
    try {
      const saved = this.recovery.read();
      if (saved?.pending?.body?.Project === project) this.pending = { ...saved.pending, uncertain: true };
    } catch { this.message = storageMessage; }
  }
  persist() {
    try { this.recovery.write({ pending: this.pending }); return true; }
    catch { this.message = storageMessage; this.changed(); return false; }
  }
  reconnect(api) { this.api = api; this.generation++; this.preview = null; this.current = false; this.changed(); void this.refresh(); }
  setTasks(refs) {
    if (same(this.taskRefs, refs)) return;
    this.taskRefs = copy(refs); this.generation++; this.preview = null; this.current = false;
    this.changed(); return this.refresh();
  }
  async refresh(silent = false) {
    if (this.busy) return;
    const generation = this.generation;
    const before = JSON.stringify([this.targets, [...this.statuses], this.current, this.mutable, this.message]);
    this.busy = true; this.current = false; if (!silent) this.changed();
    try {
      const [targets, authority] = await Promise.all([this.api('/api/development/permissions', { Project:this.project }), this.api('/api/settings/query', { Project:this.project })]);
      if (!Array.isArray(targets) || authority.Project !== this.project) throw new Error('권한 조회 불일치');
      const statuses = new Map();
      if (this.taskRefs) {
        const initial = await this.api('/api/development/delegation/targets', { Project:this.project, Tasks:this.taskRefs });
        if (!Array.isArray(initial)) throw new Error('작업 권한 조회 불일치');
        targets.splice(0, targets.length, ...initial);
      }
      for (const target of targets) if (target.DelegationCommand) {
        const status = await this.api('/api/development/delegation/query', { Project:this.project, Command:target.DelegationCommand });
        if (status.Delegation?.ID !== target.DelegationID || status.Delegation.Payload.Project !== this.project || status.Delegation.Payload.Command !== target.DelegationCommand) throw new Error('승인 기록 불일치');
        status.ScopeStale = target.Kind === 'task' && !same(status.Delegation.Payload.ScopeDigest, target.ScopeDigest);
        statuses.set(target.Run, status);
      }
      if (generation !== this.generation) return;
      this.targets = targets; this.statuses = statuses; this.mutable = authority.Mutations; this.current = true;
      if (this.preview && !targets.some(t => same(t, this.preview.Target))) this.preview = null;
      this.message = '';
    } catch { this.message = '실행 권한을 확인하지 못했습니다. 다시 불러오세요.'; }
    finally {
      this.busy = false;
      if (!silent || before !== JSON.stringify([this.targets, [...this.statuses], this.current, this.mutable, this.message])) this.changed();
      if (generation !== this.generation) void this.refresh();
    }
  }
  async inspect(target, hours) {
    if (this.busy || this.pending || !this.current) return;
    const generation = this.generation;
    this.busy = true; this.preview = null; this.changed();
    try {
      const p = target.Kind === 'task'
        ? await this.api('/api/development/delegation/preview', { Project:this.project, Goal:target.Goal, Task:target.Task, Hours:Number(hours) })
        : await this.api('/api/development/permission/preview', { Project:this.project, Kind:target.Kind, Run:target.Run, Hours:Number(hours) });
      if (generation !== this.generation) return;
      if (!same(p.Target, target) || p.Approval?.Project !== this.project || p.Approval.Command !== p.ID || !Number.isFinite(Date.parse(p.ValidUntil))) throw new Error('미리보기 대상이 변경되었습니다.');
      this.preview = p; this.message = '';
    } catch { this.message = '권한 대상이 변경되었거나 사용할 수 없습니다. 새로고침 후 다시 확인하세요.'; }
    finally { this.busy = false; this.changed(); if (generation !== this.generation) void this.refresh(); }
  }
  async approve(acknowledged) {
    if (this.busy || this.pending || !this.current || !this.mutable || !acknowledged || !this.preview) return;
    if (Date.parse(this.preview.ValidUntil) <= Date.now()) { this.preview = null; this.message = '미리보기가 만료되었습니다. 다시 확인하세요.'; this.changed(); return; }
    this.pending = { preview:{ ID:this.preview.ID, Approval:copy(this.preview.Approval) }, body:{ Project:this.project, Preview:this.preview.ID, Acknowledged:true } };
    await this.send();
  }
  async send() {
    if (this.busy || !this.pending) return;
    if (!this.persist()) return;
    this.busy = true; this.changed();
    const pending = this.pending;
    try {
      const receipt = await this.api('/api/development/permission/approve', copy(pending.body));
      this.acceptReceipt(receipt, pending);
    } catch (error) {
      if (error.definitive && !pending.uncertain) { this.pending = null; this.preview = null; this.message = '승인 대상이 변경되었거나 만료되었습니다. 새로고침 후 다시 검토하세요.'; }
      else { pending.uncertain = true; this.message = '승인 결과를 확인하지 못했습니다. 결과 다시 확인을 누르세요.'; }
    } finally { this.busy = false; this.changed(); }
    this.persist();
    if (!this.pending) await this.refresh();
  }
  acceptReceipt(receipt, pending) {
    const a = receipt?.Payload, expected = pending.preview.Approval;
    if (!receipt.ID || !a || Object.keys(expected).some(key => ['ApprovedAt','ExpiresAt'].includes(key) ? Date.parse(a[key]) !== Date.parse(expected[key]) : !same(a[key],expected[key]))) throw new Error('승인 결과 불일치');
    this.pending = null; this.preview = null; this.message = '실행 권한을 승인했습니다.';
  }
  async reconcile() {
    if (this.busy || !this.pending) return;
    this.busy = true; this.changed();
    try {
      const status = await this.api('/api/development/delegation/query', { Project:this.project, Command:this.pending.preview.Approval.Command });
      this.acceptReceipt(status.Delegation, this.pending);
    } catch { this.message = '원래 승인 결과를 확인 중입니다. 새 승인은 만들지 않습니다.'; }
    finally { this.busy = false; this.changed(); }
    this.persist();
    if (this.pending) await this.send(); else await this.refresh();
  }
  async revoke(target) {
    if (this.busy || this.pending || !this.mutable || !this.current) return;
    this.busy = true; this.changed();
    try {
      await this.api('/api/development/delegation/revoke', { Project:this.project, Command:`revoke-${target.DelegationCommand}`, DelegationID:target.DelegationID, DelegationCommand:target.DelegationCommand });
    } catch { this.message = '회수 결과를 확인하지 못했습니다. 새로고침 후 필요하면 같은 승인을 다시 회수하세요.'; }
    finally { this.busy = false; this.changed(); }
    await this.refresh();
  }
}
