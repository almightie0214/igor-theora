import { recoverCommand, recoveryStore } from './recovery-store.js';
const base = '/api/studio/accounts';
const revision = value => Number.isSafeInteger(value) && value > 0;
const actions = ['create', 'rename', 'configure', 'disable', 'disconnect'];
// Never retain arbitrary response fields or provider diagnostics in UI state.
function account(value) {
  if (!value || !value.ID || !revision(value.Revision) || typeof value.Active !== 'boolean') throw new Error('account evidence');
  const out = Object.fromEntries(['ID', 'Revision', 'Name', 'Provider', 'Auth', 'Active', 'Priority'].filter(k => value[k] !== undefined).map(k => [k, value[k]]));
  if (value.Usage) out.Usage = accountUsage(value.Usage);
  return out;
}
function accountUsage(value) {
  const pick = (source, keys) => Object.fromEntries(keys.filter(k => source[k] !== undefined).map(k => [k, source[k]]));
  return { ObservedAt: value.ObservedAt, Windows: (value.Windows ?? []).map(w => pick(w, ['Name', 'Duration', 'ResetAt', 'UsedPercent'])) };
}
export function loginDestination(value) {
  const url = new URL(value);
  if (url.origin !== 'https://auth.openai.com' || url.pathname !== '/oauth/authorize' || url.username || url.password || url.hash) throw new Error('OAuth destination');
  return url;
}
export class AccountSettingsController {
  constructor(project, api, changed, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { project, api, changed, commandID, accounts: [], freshness: 'disconnected', busy: false, command: { state: 'idle' }, login: null, observation: null, error: '' });
    recoverCommand(this, 'accounts');
    this.loginRecovery = recoveryStore('login-attempt', project);
    try { const saved = this.loginRecovery.read(); if (saved?.ID) this.login = { ID:saved.ID, Account:saved.Account, State:'waiting' }; } catch {}
  }
  get canMutate() { return this.freshness === 'current' && !this.busy && this.command.state !== 'pending'; }
  async refresh(snapshot) {
    if (this.busy) return;
    this.busy = true; this.freshness = 'loading'; this.error = ''; this.changed();
    try {
      const result = await (snapshot ?? this.api(`${base}/query`, { Project: this.project }));
      if (result?.Project !== this.project || !Array.isArray(result.Accounts)) throw new Error('evidence');
      this.accounts = result.Accounts.map(account); this.freshness = 'current';
    } catch { this.freshness = 'stale'; this.error = '계정을 불러오지 못했습니다. 연결을 확인한 뒤 새로고침하세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  checkRevision(id, expected) {
    if (!revision(expected) || this.accounts.find(a => a.ID === id)?.Revision !== expected) throw new Error('계정 상태가 변경되었습니다. 새로고침한 뒤 다시 선택하세요.');
  }
  async observe(id) {
    if (!this.canMutate) return;
    const selected = this.accounts.find(a => a.ID === id);
    if (!selected?.Active || selected.Auth !== 'ready') return;
    this.busy = true; this.error = ''; this.observation = null; this.changed();
    try {
      const result = await this.api(`${base}/observe`, { Project: this.project, Account: id });
      if (result?.Project !== this.project || result.Account !== id || !result.Catalog?.Revision || !result.Quota?.Revision || !Array.isArray(result.Catalog.Models) || (result.Quota.Windows !== null && !Array.isArray(result.Quota.Windows))) throw new Error('observation evidence');
      const pick = (value, keys) => Object.fromEntries(keys.filter(k => value[k] !== undefined).map(k => [k, structuredClone(value[k])]));
      selected.Usage = accountUsage(result.Quota);
      this.observation = {
        Account: id, AccountRevision: selected.Revision,
        Catalog: { ...pick(result.Catalog, ['Revision', 'ObservedAt']), Models: result.Catalog.Models.map(m => pick(m, ['ID', 'Efforts', 'Tiers', 'Capabilities', 'ToolMode'])) },
        Quota: { ...pick(result.Quota, ['Revision', 'ObservedAt']), Windows: (result.Quota.Windows ?? []).map(w => pick(w, ['Name', 'Duration', 'ResetAt', 'UsedPercent'])) },
      };
    } catch { this.error = '카탈로그 / 사용량 조회 실패 · 연결과 계정 상태를 확인하세요. 자동 재조회하지 않습니다.'; }
    finally { this.busy = false; this.changed(); }
  }
  async submit(action, draft) {
    if (!this.canMutate) return;
    if (!actions.includes(action)) throw new Error('지원하지 않는 account command');
    if (action !== 'create') this.checkRevision(draft.Account, draft.Revision);
    const fields = action === 'create' ? ['Name'] : action === 'rename' ? ['Account', 'Revision', 'Name'] : action === 'configure' ? ['Account', 'Revision', 'Priority'] : ['Account', 'Revision'];
    const payload = { Project: this.project, Command: this.commandID(), Action: action, ...Object.fromEntries(fields.map(k => [k, draft[k]])) };
    this.command = { state: 'pending', payload, retryable: false };
    await this.send();
  }
  async retry() { if (!this.busy && this.command.state === 'pending' && this.command.retryable) await this.send(); }
  async send() {
    this.busy = true; this.command.retryable = false; this.error = ''; this.changed();
    let accepted = false;
    try {
      const p = this.command.payload;
      const result = await this.api(`${base}/command`, structuredClone(p));
      const a = account(result.Account);
      if (result.Project !== p.Project || result.Command !== p.Command || result.Action !== p.Action || a.Revision !== (p.Revision ?? 0) + 1 || (p.Account && a.ID !== p.Account)) throw new Error('receipt');
      if ((p.Action === 'create' || p.Action === 'rename') && a.Name !== p.Name) throw new Error('name');
      if (p.Action === 'configure' && a.Priority !== p.Priority) throw new Error('priority');
      if (['disable', 'disconnect'].includes(p.Action) && a.Active) throw new Error('active');
      if (p.Action === 'disconnect' && a.Auth !== 'revoked') throw new Error('auth');
      this.command = { ...this.command, state: 'accepted', receipt: { Project: result.Project, Command: result.Command, Action: result.Action, Account: a } }; accepted = true;
    } catch (error) {
      const unresolved = this.command.unresolved || !error.definitive;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved, reason: unresolved ? '응답 미확인 · 동일 원본만 재확인하세요.' : 'Owner 거부 · revision/입력/권한을 확인하고 새로고침하세요.' };
      this.freshness = 'stale';
    } finally { this.busy = false; this.changed(); }
    if (accepted) await this.refresh();
  }
  async begin(id, expected, open) {
    if (!this.canMutate || ['waiting', 'verifying'].includes(this.login?.State)) return;
    if (id) this.checkRevision(id, expected);
    this.busy = true; this.error = ''; this.changed();
    try {
      const result = await this.api(`${base}/login/begin`, { Project: this.project, RequestID: this.commandID(), Account: id, Revision: expected });
      if (!result?.ID) throw new Error('attempt');
      this.login = { ID: result.ID, State: 'waiting', Account: id };
      this.loginRecovery.write({ ID:result.ID, Account:id });
      // One-shot handoff only: no URL in command receipt, DOM, storage or logs.
      open(loginDestination(result.URL).href);
    } catch { this.error = '로그인 창을 열지 못했거나 응답을 확인하지 못했습니다. 상태 확인 또는 취소 후 다시 로그인하세요. 확인할 수 없으면 5분 뒤 다시 시도하세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  async loginAction(action) {
    if (this.busy || !this.login?.ID || !['status', 'cancel'].includes(action)) return;
    this.busy = true; this.error = ''; this.changed();
    let activated = false;
    try {
      const result = await this.api(`${base}/login/${action}`, { Project: this.project, RequestID: this.commandID(), Attempt: this.login.ID });
      if (result?.ID !== this.login.ID || !['waiting', 'verifying', 'activated', 'failed', 'cancelled', 'timed_out', 'interrupted', 'untracked'].includes(result.State)) throw new Error('attempt');
      this.login = { ID: result.ID, State: result.State, Account: result.Account || this.login.Account }; activated = result.State === 'activated' && this.completedLogin !== result.ID;
      if (activated) this.completedLogin = result.ID;
      if (result.State === 'untracked') this.error = '이전 로그인 상태를 확인할 수 없습니다. 계정을 새로고침하세요. 연결되지 않았다면 이전 로그인 창을 닫고 5분 뒤 다시 로그인하세요.';
    } catch { this.error = '로그인 상태를 확인하지 못했습니다. 연결을 확인하고 다시 상태 확인을 누르세요.'; }
    finally { this.busy = false; this.changed(); }
    if (activated) {
      await this.refresh();
      if (this.login.Account && this.canMutate) await this.observe(this.login.Account);
    }
  }
}
