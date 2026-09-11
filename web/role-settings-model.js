import { recoverCommand } from './recovery-store.js';
const copy = value => structuredClone(value);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const revision = n => Number.isSafeInteger(n) && n > 0;
const digest = d => Array.isArray(d) && d.length === 32 && d.every(n => Number.isInteger(n) && n >= 0 && n <= 255) && d.some(n => n !== 0);
// Compare canonical owner collections without depending on JSON object key order.
const canonical = value => Array.isArray(value) ? value.map(canonical).sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b))) : value && typeof value === 'object' ? Object.fromEntries(Object.keys(value).sort().map(k => [k, canonical(value[k])])) : value;
const contentMatches = (receipt, payload) => ['Registry', 'Contracts', 'Routes', 'Materials'].every(k => same(canonical(receipt[k] ?? []), canonical(payload[k] ?? [])));
export const roles = [['implementer', '구현'], ['reviewer', '독립 검토'], ['fixer', '수정'], ['maestro-conductor', '예외 조정']];
export function roleDraft(config, role) {
  return copy(config.Routes?.find(r => r.Role === role) ?? { Role: role, Provider: '', Model: '', Protocol: '', Effort: '', Tier: '', RequiredCapabilities: [], ApprovedPool: [], CatalogRevisions: {}, Policy: { ID: '', Revision: '' } });
}
export class RoleSettingsController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, current: null, context: null, command: { state: 'idle' }, freshness: 'disconnected', busy: false, refreshing: false, looking: false, validation: null, error: '' });
    recoverCommand(this, 'roles');
  }
  get canMutate() { return this.freshness === 'current' && this.context?.Mutations && !this.busy && !this.refreshing && !this.looking && this.command.state !== 'pending'; }
  checkConfig(value) {
    if (value?.Project !== this.project || !revision(value.Revision) || !digest(value.Digest) || value.SchemaVersion !== 1 || !Array.isArray(value.Registry?.Roles)) throw new Error('Crew revision evidence 불일치');
  }
  async refresh() {
    if (this.busy || this.refreshing || this.looking) return;
    this.refreshing = true; this.freshness = 'loading'; this.error = ''; this.changed();
    try {
      const [context, current] = await Promise.all([this.api('/api/settings/query', { Project: this.project }), this.api('/api/crew/current', { Project: this.project })]);
      this.checkConfig(current);
      if (context?.Project !== this.project || typeof context.Mutations !== 'boolean') throw new Error('Project authority evidence 불일치');
      Object.assign(this, { context, current, freshness: 'current' });
    } catch (error) { this.freshness = 'stale'; this.error = `${error.message} · Crew 설정을 조회하지 못했습니다. 기존 설정은 이전 snapshot입니다.`; }
    finally { this.refreshing = false; this.changed(); }
  }
  checkDraft(route, baseRevision) {
    if (baseRevision !== this.current.Revision) throw new Error('역할 초안 revision 충돌 · 최신 설정을 검토하고 초안을 다시 작성하세요.');
    if (!roles.some(([id]) => id === route.Role) || !this.current.Registry.Roles.some(r => r.ID === route.Role)) throw new Error('Crew에 등록된 역할만 편집할 수 있습니다.');
  }
  async validate(route, baseRevision) {
    const body = { Project: this.project, Revision: baseRevision, Route: copy(route) };
    const result = await this.api('/api/studio/role/validate', body);
    if (result?.Project !== this.project || result.Revision !== baseRevision || !same(canonical(result.Route), canonical(body.Route)) || typeof result.Valid !== 'boolean' || !Array.isArray(result.Issues)) throw new Error('Studio validation evidence 불일치');
    this.validation = result;
    return result.Valid && result.Issues.length === 0;
  }
  async accountChoices() {
    const result = await this.api('/api/studio/role/accounts', { Project: this.project });
    if (result?.Project !== this.project || !Array.isArray(result.Accounts) || !result.Policy) throw new Error('프로젝트 계정을 불러오지 못했습니다. 새로고침 후 다시 시도하세요.');
    this.accounts = copy(result.Accounts);
    this.accountPolicy = structuredClone(result.Policy);
    return this.accounts;
  }
  async observeAccounts(ids) {
    if (!this.canMutate) throw new Error('현재 역할 설정과 권한을 먼저 조회하세요.');
    if (!ids.length || new Set(ids).size !== ids.length) throw new Error('사용할 계정을 선택하세요.');
    this.busy = true; this.error = ''; this.changed();
    try {
      const accounts = await this.accountChoices();
      return ids.map(id => {
        const a = accounts.find(a => a.ID === id);
        if (!a) throw new Error('이 프로젝트에서 사용할 수 없는 계정입니다. 관리자에게 계정 연결을 요청하세요.');
        if (a.Issue || !a.CatalogRevision) throw new Error('저장된 모델 목록이 없거나 만료됐습니다. 관리자에게 AI 계정 화면에서 모델·사용량 새로고침을 요청하세요.');
        return { Account: id, Revision: a.CatalogRevision, Models: a.Models };
      });
    } finally { this.busy = false; this.changed(); }
  }
  async check(route, baseRevision) {
    if (!this.canMutate) return;
    this.checkDraft(route, baseRevision);
    this.busy = true; this.validation = null; this.error = ''; this.changed();
    try { await this.validate(route, baseRevision); }
    catch (error) { this.error = error.message; this.freshness = 'stale'; }
    finally { this.busy = false; this.changed(); }
  }
  async save(route, baseRevision) {
    return this.saveRoutes([route], baseRevision);
  }
  async saveRoutes(routes, baseRevision) {
    if (!this.canMutate) return;
    if (!routes.length || new Set(routes.map(r => r.Role)).size !== routes.length) throw new Error('적용할 역할을 선택하세요.');
    for (const route of routes) this.checkDraft(route, baseRevision);
    this.busy = true; this.validation = null; this.error = ''; this.changed();
    try {
      for (const route of routes) {
        if (!await this.validate(route, baseRevision)) {
          this.error = `${roles.find(([id]) => id === route.Role)?.[1]} 역할에서 지원하지 않는 설정입니다. 모델·계정과 요구사항을 확인하세요.`;
          return;
        }
      }
      const config = this.current;
      const payload = { Project: this.project, Command: this.commandID(), ExpectedRevision: baseRevision, SchemaVersion: config.SchemaVersion, Registry: copy(config.Registry), Contracts: copy(config.Contracts ?? []), Materials: copy(config.Materials ?? []), Routes: [...copy(config.Routes ?? []).filter(r => !routes.some(next => next.Role === r.Role)), ...copy(routes)] };
      this.command = { state: 'pending', payload, retryable: false };
    } catch (error) { this.error = error.message; this.freshness = 'stale'; }
    finally { this.busy = false; this.changed(); }
    if (this.command.state === 'pending') await this.send();
  }
  async retry() {
    if (!this.busy && !this.refreshing && !this.looking && this.command.state === 'pending' && this.command.retryable) await this.send();
  }
  verifyReceipt(receipt, payload) {
    this.checkConfig(receipt);
    if (receipt.Revision !== payload.ExpectedRevision + 1 || !contentMatches(receipt, payload)) throw new Error('Crew command receipt 불일치');
  }
  async send() {
    this.busy = true; this.command.retryable = false; this.changed();
    let accepted = false;
    try {
      const receipt = await this.api('/api/crew/publish', copy(this.command.payload));
      this.verifyReceipt(receipt, this.command.payload);
      this.command = { ...this.command, state: 'accepted', receipt, retryable: false }; accepted = true;
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved, reason: error.message };
      this.freshness = 'stale';
    } finally { this.busy = false; this.changed(); }
    if (accepted) await this.refresh();
  }
  async lookup(value) {
    if (this.busy || this.refreshing || this.looking) return;
    const requested = Number(value);
    if (!revision(requested)) throw new Error('exact revision은 1 이상 안전한 정수여야 합니다.');
    this.looking = true; this.history = null; this.changed();
    try {
      const receipt = await this.api('/api/crew/query', { Project: this.project, Revision: requested });
      this.checkConfig(receipt);
      if (receipt.Revision !== requested) throw new Error('exact revision 불일치');
      // Exact content is history evidence, not proof of a command identity. Only
      // replaying the original command resolves an ambiguous publish outcome.
      this.history = receipt;
    } finally { this.looking = false; this.changed(); }
  }
}
