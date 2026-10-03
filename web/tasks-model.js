import { recoverCommand } from './recovery-store.js';
import { openProjectChanges } from './project-changes.js';
import { openRunLogStream } from './run-log-stream.js';
// Draft validation is an input aid; Flow remains the Graph and authority validator.
export function parseDraft(raw, project) {
  const c = JSON.parse(raw);
  const text = value => typeof value === 'string' && value.trim().length > 0;
  const revision = value => Number.isSafeInteger(value) && value >= 0;
  const graph = value => value && text(value.ID) && revision(value.Revision) && value.Revision > 0;
  if (!c || c.Project !== project || c.Bundle?.Project !== project) throw new Error('현재 Project와 draft Project가 일치해야 합니다.');
  if (!text(c.CommandID) || !revision(c.ExpectedCurrentRevision)) throw new Error('CommandID와 ExpectedCurrentRevision이 필요합니다.');
  const b = c.Bundle;
  if (!text(b.ID) || !text(b.Key) || !text(b.Objective) || !graph(b.Graph)) throw new Error('Goal ID, Key, Objective와 Graph revision을 확인하세요.');
  if (!Array.isArray(b.Tasks) || !b.Tasks.length) throw new Error('Task가 하나 이상 필요합니다.');
  const ids = new Set(), keys = new Set();
  for (const task of b.Tasks) {
    if (!task || !text(task.ID) || !text(task.Key) || !text(task.Objective) || ids.has(task.ID) || keys.has(task.Key)) throw new Error('Task ID/Key는 고유해야 하며 Objective가 필요합니다.');
    if (!Array.isArray(task.Workflow?.Units) || !task.Workflow.Units.length || !Array.isArray(task.Workflow.Required) || !task.Workflow.Required.length) throw new Error('Task 업무와 필수 결과가 필요합니다.');
    ids.add(task.ID); keys.add(task.Key);
  }
  for (const edge of b.Edges || []) {
    if (!ids.has(edge.From) || !ids.has(edge.To) || edge.From === edge.To) throw new Error('Task dependency는 이 Goal 안의 다른 Task를 참조해야 합니다.');
  }
  return c;
}

export function createAPI(bearer, transport = fetch) {
  const api = async (route, payload) => {
    if (!['/api/projects/query', '/api/projects/open', '/api/projects/directories', '/api/development/delegation/targets', '/api/development/delegation/preview', '/api/development/delegation/query', '/api/development/delegation/revoke', '/api/authoring/case/save', '/api/authoring/case/query', '/api/authoring/case/prepare', '/api/authoring/case/approve', '/api/authoring/case/receipt', '/api/authoring/case/publish', '/api/authoring/case/projection', '/api/authoring/call/generate', '/api/authoring/call/query', '/api/authoring/templates', '/api/authoring/preview', '/api/authoring/publish', '/api/development/integration/query', '/api/development/query', '/api/development/gates', '/api/development/permissions', '/api/development/permission/preview', '/api/development/permission/approve', '/api/studio/profile/revoke', '/api/development/wake', '/api/studio/rotation', '/api/studio/rotation/query', '/api/resources/query', '/api/studio/accounts/query', '/api/studio/accounts/observe', '/api/studio/accounts/command', '/api/studio/accounts/login/begin', '/api/studio/accounts/login/status', '/api/studio/accounts/login/cancel', '/api/crew/current', '/api/crew/query', '/api/crew/publish', '/api/studio/role/validate', '/api/studio/role/accounts', '/api/settings/query', '/api/studio/profiles/query', '/api/studio/profile/query', '/api/flow/tasks/query', '/api/flow/publish', '/api/flow/runtime/query', '/api/flow/scope/query', '/api/flow/scope/progress', '/api/flow/control', '/api/flow/control/query', '/api/execution/query', '/api/execution/control/preview', '/api/execution/control/start', '/api/execution/control/stop', '/api/execution/control/query', '/api/run/query', '/api/run/agent/query', '/api/run/log/query', '/api/run/tool/query', '/api/run/logs/query', '/api/run/checkpoints/query', '/api/run/messages/submit', '/api/run/messages/query', '/api/task/messages/submit', '/api/task/messages/query', '/api/task/messages/target', '/api/task/requirements/query', '/api/task/requirements/preview', '/api/task/requirements/approve', '/api/task/requirements/apply'].includes(route)) throw new Error('지원하지 않는 API입니다.');
    const response = await transport(route, {
      method: 'POST', headers: { 'Content-Type': 'application/json', ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}) },
      body: JSON.stringify(payload), cache: 'no-store', credentials: 'omit', redirect: 'error', signal: AbortSignal.timeout(30000),
    }).catch(error => { throw Object.assign(error, { transientReadFailure: true }); });
    if (!response.ok) {
      // Never echo raw server/provider text. 5xx/transport failures may follow a
      // committed mutation, so only an exact replay may resolve their outcome.
      let code = `HTTP ${response.status} · ${response.status === 401 ? '인증이 만료되었습니다. 프로젝트 연결에서 인증을 갱신하세요.' : response.status === 403 ? '편집 권한이 없습니다. 프로젝트 관리자에게 권한을 요청하세요.' : '요청을 처리하지 못했습니다. 연결을 확인하고 다시 시도하세요.'}`;
      let ownerCode = '';
      try { const body = await response.json(); if (/^[a-z_]{1,80}$/.test(body.Error)) { ownerCode = body.Error; code += ` · ${ownerCode}`; } } catch { /* Non-JSON authority response. */ }
      throw Object.assign(new Error(code), { status: response.status, code: ownerCode, definitive: response.status >= 400 && response.status < 500 && response.status !== 408 });
    }
    return response.json().catch(error => {
      // This request's only abort source is its timeout, including during body reads.
      if (['TypeError', 'TimeoutError', 'AbortError'].includes(error.name)) error.transientReadFailure = true;
      throw error;
    });
  };
  api.openRunLogStream = (payload, options = {}) => openRunLogStream(bearer, payload, { ...options, transport });
  api.openProjectChanges = (project, options) => openProjectChanges(bearer, project, { ...options, transport });
  return api;
}

export class TaskController {
  constructor(project, api, changed) {
    this.project = project;
    this.api = api;
    this.changed = changed;
    this.snapshot = null;
    this.freshness = 'disconnected';
    this.command = { state: 'idle' };
    this.busy = false;
    this.refreshing = false;
    recoverCommand(this, 'tasks');
  }

  async refresh(background = false) {
    // A publish receipt arriving during an older query must trigger a later
    // owner read, rather than treating that in-flight snapshot as its refresh.
    if (this.refreshing) { if (background) return; this.refreshAgain = true; return this.refreshPromise; }
    this.refreshing = true;
    const foreground = !background || !this.snapshot;
    let notify = foreground;
    if (foreground) { this.freshness = this.snapshot ? 'stale' : 'loading'; this.changed(); }
    this.refreshPromise = (async () => {
      try {
        const snapshot = await this.api('/api/flow/tasks/query', { Project: this.project });
        if (snapshot?.Project !== this.project || !Array.isArray(snapshot.Goals)) throw new Error('잘못된 owner projection');
        if (JSON.stringify(snapshot) !== JSON.stringify(this.snapshot)) { this.snapshot = snapshot; notify = true; }
		if (this.freshness !== 'current') notify = true;
        this.freshness = 'current';
      } catch {
        this.freshness = this.snapshot ? 'stale' : 'error';
        notify = true;
      } finally {
        this.refreshing = false;
        if (notify) this.changed();
        if (this.refreshAgain) { this.refreshAgain = false; await this.refresh(); }
      }
    })();
    return this.refreshPromise;
  }

  async submit(raw) {
    if (this.busy || this.command.state === 'pending') return;
    const payload = parseDraft(raw, this.project);
    if (this.command.state === 'accepted' && JSON.stringify(payload) === JSON.stringify(this.command.payload)) return;
    this.command = { state: 'pending', payload, retryable: false };
    await this.send();
  }

  async retry() {
    if (this.busy || this.command.state !== 'pending' || !this.command.retryable) return;
    await this.send();
  }

  async send() {
    this.busy = true;
    this.command.retryable = false;
    this.changed();
    try {
      const receipt = await this.api('/api/flow/publish', this.command.payload);
      const b = this.command.payload.Bundle;
      if (receipt?.GoalID !== b.ID || receipt.Graph?.ID !== b.Graph.ID || receipt.Graph?.Revision !== b.Graph.Revision) throw new Error('receipt 불일치');
      this.command = { ...this.command, state: 'accepted', receipt, reason: '', retryable: false, unresolved: false };
      await this.refresh();
    } catch (error) {
      // A rejected replay describes only that attempt, not a prior commit whose
      // response was lost. Keep that uncertainty until an exact receipt resolves it.
      const unresolved = this.command.unresolved || !error.definitive;
      const reason = unresolved
        ? '원본 응답 미확인 · 인증/연결을 확인한 뒤 같은 command로 재확인하세요.'
        : error.message;
      this.command = { ...this.command, state: unresolved ? 'pending' : 'rejected', errorStatus:error.status, unresolved, retryable: unresolved, reason };
    } finally {
      this.busy = false;
      this.changed();
    }
  }
}
