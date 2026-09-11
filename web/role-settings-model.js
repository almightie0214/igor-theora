const copy = value => structuredClone(value);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const revision = n => Number.isSafeInteger(n) && n > 0;
const digest = d => Array.isArray(d) && d.length === 32 && d.every(n => Number.isInteger(n) && n >= 0 && n <= 255) && d.some(n => n !== 0);
// Compare canonical owner collections without depending on JSON object key order.
const canonical = value => Array.isArray(value) ? value.map(canonical).sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b))) : value && typeof value === 'object' ? Object.fromEntries(Object.keys(value).sort().map(k => [k, canonical(value[k])])) : value;
const contentMatches = (receipt, payload) => ['Registry', 'Contracts', 'Routes', 'Materials'].every(k => same(canonical(receipt[k] ?? []), canonical(payload[k] ?? [])));
export const roles = [['implementer', 'Implementer'], ['reviewer', 'Reviewer'], ['fixer', 'Fixer'], ['maestro-conductor', 'Conductor']];
export function roleDraft(config, role) {
  return copy(config.Routes?.find(r => r.Role === role) ?? { Role: role, Provider: '', Model: '', Protocol: '', Effort: '', Tier: '', LocalReserveTokens: 0, RequiredCapabilities: [], ApprovedPool: [], CatalogRevisions: {}, Policy: { ID: '', Revision: '' } });
}
export class RoleSettingsController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, current: null, context: null, command: { state: 'idle' }, freshness: 'disconnected', busy: false, refreshing: false, looking: false, validation: null, error: '' });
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
    const [result, connections, policy] = await Promise.all([
      this.api('/api/studio/accounts/query', { Project: this.project }),
      this.api('/api/studio/accounts/connections', { Project: this.project }),
      this.api('/api/studio/rotation/query', { Project: this.project, Provider: 'openai', Revision: 0 }),
    ]);
    if (result?.Project !== this.project || !Array.isArray(result.Accounts) || !Array.isArray(connections) || policy?.Provider !== 'openai') throw new Error('계정을 불러오지 못했습니다. 계정 화면에서 프로젝트 연결을 확인하세요.');
    this.accounts = result.Accounts.filter(a => a.Active && a.Auth === 'ready' && connections.includes(a.ID)).map(a => ({ ID: a.ID, Name: a.Name }));
    this.accountPolicy = { ID: 'openai', Revision: String(policy.Revision) };
    return this.accounts;
  }
  async observeAccounts(ids) {
    if (!this.canMutate) throw new Error('현재 역할 설정과 권한을 먼저 조회하세요.');
    if (!ids.length || ids.some(id => typeof id !== 'string' || !id.trim()) || new Set(ids).size !== ids.length) throw new Error('조회할 계정을 중복 없이 선택하세요.');
    this.busy = true; this.error = ''; this.changed();
    try {
      const observations = [];
      for (const id of ids) {
        const result = await this.api('/api/studio/accounts/observe', { Project: this.project, Account: id });
        if (result?.Project !== this.project || result.Account !== id || typeof result.Catalog?.Revision !== 'string' || !result.Catalog.Revision || !Array.isArray(result.Catalog.Models) || result.Catalog.Models.some(model => typeof model.ID !== 'string' || !model.ID)) throw new Error('계정 카탈로그 응답이 일치하지 않습니다.');
        observations.push({ Account: id, Revision: result.Catalog.Revision, Models: result.Catalog.Models.map(model => ({ ID: model.ID, Efforts: model.Efforts, Tiers: model.Tiers })) });
      }
      return observations;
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
    if (!this.canMutate) return;
    this.checkDraft(route, baseRevision);
    this.busy = true; this.validation = null; this.error = ''; this.changed();
    try {
      if (!await this.validate(route, baseRevision)) return;
      const config = this.current;
      const payload = { Project: this.project, Command: this.commandID(), ExpectedRevision: baseRevision, SchemaVersion: config.SchemaVersion, Registry: copy(config.Registry), Contracts: copy(config.Contracts ?? []), Materials: copy(config.Materials ?? []), Routes: [...copy(config.Routes ?? []).filter(r => r.Role !== route.Role), copy(route)] };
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
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', unresolved, retryable: unresolved, reason: error.message };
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
