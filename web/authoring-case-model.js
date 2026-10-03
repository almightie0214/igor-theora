import { GoalAuthoring } from './goal-authoring-model.js';

const copy = value => structuredClone(value);
const same = (a, b) => {
  if (a === b) return true;
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object' || Array.isArray(a) !== Array.isArray(b)) return false;
  const keys = Object.keys(a);
  return keys.length === Object.keys(b).length && keys.every(key => Object.hasOwn(b, key) && same(a[key], b[key]));
};
const id = () => crypto.randomUUID();

// Reuse the existing form/catalog while the server owns revisions and the exact
// approved command. Browser persistence holds retry identities, never authority.
export class AuthoringCase extends GoalAuthoring {
  constructor(project, api, changed, accepted, storage = sessionStorage) {
    super(project, api, changed, accepted, storage);
    let saved;
    try { saved = JSON.parse(storage.getItem(this.storageKey) || 'null'); } catch { saved = null; }
    this.workflow = saved?.workflow || { Case: id(), Input: '', Dependencies: [], Questions: [] };
    const keys = this.draft.Tasks.map(task => task.Key || id());
    this.draft.Tasks = this.draft.Tasks.map((task, index) => ({ ...task, Key: keys[index], Predecessors: task.Predecessors.map(key => typeof key === 'number' ? keys[key] : key) }));
    if (!this.workflow.preparation && this.state === 'pending') {
      this.message = '이전 수동 등록의 결과가 미확정입니다. 같은 등록 결과를 확인하세요.';
    }
    this.agents = [];
  }
  newTask() { return { ...super.newTask(), Key: id() }; }
  save() {
    try { this.storage.setItem(this.storageKey, JSON.stringify({ draft: this.draft, state: this.state, workflow: this.workflow })); return true; }
    catch { this.message = '초안 복구 정보를 보관하지 못했습니다. 저장 공간을 확인하세요.'; return false; }
  }
  async load() {
    await super.load();
    try {
      const config = await this.api('/api/crew/current', { Project: this.project });
      this.agents = config.Registry?.Agents || [];
      if (!this.workflow.Agent) this.workflow.Agent = this.agents[0]?.ID || '';
    } catch { this.message = '역할 설정을 불러오지 못했습니다. 직접 편집은 계속할 수 있습니다.'; }
    this.changed();
  }
  ownerDraft() {
    const previous = this.workflow.revision?.Draft;
    const Goal = { Title: this.draft.Title, Description: this.draft.Description };
    const GoalRevision = (previous?.GoalRevision || 1) + (previous && !same(previous.Goal, Goal) ? 1 : 0);
    const Tasks = this.draft.Tasks.map(task => {
      const prior = previous?.Tasks.find(item => item.Key === task.Key);
      const changed = !prior || ['Title', 'Content', 'Predecessors'].some(key => !same(prior[key], task[key]));
      return { Key: task.Key, Title: task.Title, Content: task.Content, Predecessors: task.Predecessors, SourceGoalRevision: changed ? GoalRevision : prior.SourceGoalRevision };
    });
    return { Goal, GoalRevision, Tasks, Dependencies: this.workflow.Dependencies, Questions: this.workflow.Questions };
  }
  async storeDraft() {
    const w = this.workflow;
    if (!w.Input.trim()) w.Input = `${this.draft.Title}\n${this.draft.Description}\n${this.draft.Tasks.map(task => `${task.Title}\n${task.Content}`).join('\n')}`;
    const Draft = this.ownerDraft();
    if (w.revision && same(w.revision.Draft, Draft) && (w.revision.CallID || '') === (w.CallID || '')) return w.revision;
    if (!w.pendingSave) w.pendingSave = { Project: this.project, Case: w.Case, Command: id(), ExpectedRevision: w.revision?.Revision || 0,
      Source: w.revision?.Source || { Kind: 'issue_draft', ID: w.Case, Revision: 'captured-input' }, Input: w.Input, Draft, CallID: w.CallID || '' };
    if (!this.save()) throw Error(this.message);
    const revision = await this.api('/api/authoring/case/save', copy(w.pendingSave));
    if (revision.Case !== w.Case || revision.Project !== this.project) throw Error('작성 건 불일치');
    w.revision = revision; delete w.pendingSave; this.save();
    // An interrupted save may have been retried after further local edits.
    if (!same(revision.Draft, this.ownerDraft())) return this.storeDraft();
    return revision;
  }
  query() { const r = this.workflow.revision; return { Project: this.project, Case: this.workflow.Case, Revision: r?.Revision, Digest: r?.Digest }; }
  async preview() {
    if (this.locked) return;
    this.busy = true; this.errors = []; this.message = ''; this.changed();
    try {
      await this.storeDraft();
      const result = await this.api('/api/authoring/case/prepare', this.query());
      this.errors = result.Errors || [];
      if (!this.errors.length) {
        if (!result.Preparation?.Decision || !result.Preparation?.CommandDigest) throw Error('등록 후보 없음');
        this.workflow.preparation = result.Preparation;
        this.workflow.reviewDraft = copy(this.draft);
        this.state = 'review'; this.save();
      }
    } catch { this.message = '초안 저장 또는 구성을 확인하지 못했습니다. 같은 요청으로 다시 확인하세요. 다른 창에서 수정했다면 새 작성 건으로 내용을 보관하세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  async publish() {
    const prepared = this.workflow.preparation;
    if (!prepared && this.state === 'pending') return super.publish();
    if (this.busy || !prepared || !['review', 'pending'].includes(this.state)) return;
    this.state = 'pending';
    if (!this.save()) { this.changed(); return; }
    this.busy = true; this.message = '확정한 구성의 승인·등록 결과를 확인합니다.'; this.changed();
    const command = { Project: this.project, Case: this.workflow.Case, Decision: prepared.Decision, CommandDigest: prepared.CommandDigest };
    try {
      let result = await this.api('/api/authoring/case/receipt', command);
      if (!result.Receipt) {
        if (!result.Approved) await this.api('/api/authoring/case/approve', command);
        result = await this.api('/api/authoring/case/publish', command);
      }
      if (result.RecoveringPriorRegistration) this.recoverRegistration(result.Preparation);
      if (!result.Receipt?.GoalID || !result.Receipt?.Graph?.ID) throw Error('등록 결과 미확정');
      this.workflow.receipt = result.Receipt;
      this.state = 'accepted'; this.message = this.workflow.recoveringPrior ? '이 작성 건에서 먼저 승인·등록한 구성의 결과를 복구했습니다. 이후 후보는 등록하지 않았습니다. 실행 승인은 별도입니다.' : '목표와 작업을 등록했습니다. 실행 승인은 별도입니다.'; this.save();
      await this.loadProjection(); await this.accepted();
    } catch { this.message = this.workflow.recoveringPrior ? '먼저 승인한 구성의 등록 결과가 미확정입니다. 표시된 원래 구성으로 결과를 다시 확인하세요. 이후 후보는 등록하지 않았습니다.' : '등록 결과가 미확정입니다. 같은 확정 구성과 승인 결과를 다시 확인하세요.'; this.save(); }
    finally { this.busy = false; this.changed(); }
  }
  recoverRegistration(preparation) {
    if (!preparation?.Decision || !preparation.Command?.Bundle) throw Error('원래 등록 후보 없음');
    const bundle = preparation.Command.Bundle;
    this.workflow.preparation = preparation;
    this.workflow.recoveringPrior = true;
    this.workflow.reviewDraft = { Title: bundle.Objective, Description: bundle.Description, Tasks: bundle.Tasks.map(task => ({ Key: task.ID, Title: task.Objective, Content: task.Description,
      Predecessors: (bundle.Edges || []).filter(edge => edge.To === task.ID).map(edge => edge.From) })) };
    this.save();
  }
  async generate() {
    if (this.locked || this.workflow.callRequest || !this.workflow.Input.trim() || !this.workflow.Agent) return;
    this.busy = true; this.message = '입력과 선택한 역할로 한 번 제안합니다. 실행 도구는 사용하지 않습니다.'; this.changed();
    try {
      await this.storeDraft();
      this.workflow.callRequest = { ...this.query(), Request: id(), Agent: this.workflow.Agent };
      if (!this.save()) { delete this.workflow.callRequest; throw Error(); }
      this.workflow.call = await this.api('/api/authoring/call/generate', copy(this.workflow.callRequest));
      this.message = this.callMessage(); this.save();
    } catch { this.message = '모델 호출 결과를 확인하지 못했습니다. 새 호출 대신 기존 결과를 조회하세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  async queryCall() {
    if (this.busy || !this.workflow.callRequest) return;
    this.busy = true; this.changed();
    try { this.workflow.call = await this.api('/api/authoring/call/query', copy(this.workflow.callRequest)); this.message = this.callMessage(); this.save(); }
    catch { this.message = '호출 증거를 조회하지 못했습니다. 미전송으로 간주하거나 다시 호출하지 않습니다.'; }
    finally { this.busy = false; this.changed(); }
  }
  async resumeCall() {
    if (this.busy || !this.workflow.callRequest) return;
    this.busy = true; this.changed();
    try {
      this.workflow.call = await this.api('/api/authoring/call/generate', copy(this.workflow.callRequest));
      this.message = this.callMessage(); this.save();
    } catch { this.message = '같은 작성 요청을 확인하지 못했습니다. 요청 ID를 보존했습니다. 기존 결과를 조회하세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  callMessage() {
    return ({ completed: '제안을 받았습니다. 근거와 불확실성을 검토한 뒤 초안에 채택하세요.', response_unknown: '호출 결과와 사용량이 미확정입니다. 자동 재호출하지 않습니다.', not_dispatched: '전송하지 않은 요청입니다.', invalid_proposal: '응답이 제안 형식에 맞지 않습니다. 저장된 사용량은 유지합니다.', selected: '계정을 선택했지만 전송 증거는 없습니다.' })[this.workflow.call?.State] || '호출 증거 확인이 필요합니다.';
  }
  adoptProposal() {
    const proposal = this.workflow.call?.Proposal;
    if (this.locked || !proposal) return;
    this.draft = { ...this.draft, Title: proposal.Goal.Title, Description: proposal.Goal.Description, Tasks: copy(proposal.Tasks).map(task => ({ ...task, Predecessors: task.Predecessors || [] })) };
    Object.assign(this.workflow, { Dependencies: copy(proposal.Dependencies || []), Questions: copy(proposal.Questions || []), CallID: this.workflow.call.CallID });
    this.edit(); this.changed();
  }
  async loadProjection() {
    try { this.workflow.projection = await this.api('/api/authoring/case/projection', { Project: this.project, Goal: this.workflow.receipt.GoalID }); }
    catch { this.message += ' 실행 가능 상태는 작업 화면에서 새로 확인하세요.'; }
  }
  async newDraft() {
    if (this.busy || this.state === 'pending') return;
    this.workflow = { Case: id(), Input: '', Dependencies: [], Questions: [] };
    this.draft = { Project: this.project, RegistrationKey: '', Title: '', Description: '', Template: '', Tasks: [this.newTask()] };
    this.state = 'editing'; this.errors = []; this.message = ''; this.seedTaskTemplate = true; this.save(); await this.load();
  }
}
