import { recoveryStore, storageMessage } from './recovery-store.js';
import { logText } from './log-text.js';

const sameTask = (a, b) => ['Project', 'Goal', 'Task'].every(key => a?.[key] === b?.[key]);
export class TaskRequirementsController {
  constructor(target, api, changed = () => {}, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { target, api, changed, commandID, proposed: '', error: '', readEpoch: 0 });
    this.recovery = recoveryStore('task-requirements', JSON.stringify(target));
    try {
      const saved = this.recovery.read();
      this.proposed = saved?.proposed || '';
      if (sameTask(saved?.command?.Preview, target)) { this.command = saved.command; this.pending = true; }
    } catch { this.error = storageMessage; }
  }
  dispose() { this.disposed = true; this.readEpoch++; this.changed = () => {}; }
  persist() {
    if (this.disposed) return false;
    try { this.recovery.write({ proposed: this.proposed, command: this.pending ? this.command : null }); return true; }
    catch { this.error = storageMessage; return false; }
  }
  async refresh() {
    if (this.disposed) return;
    const epoch = ++this.readEpoch;
    try {
      const value = await this.api('/api/task/requirements/query', this.target);
      if (epoch !== this.readEpoch) return;
      if (!sameTask(value, this.target)) throw Error('요구사항 identity 불일치');
      this.value = value; this.error = '';
      const adopted = value.Amendments?.find(item => item.CommandID === this.command?.CommandID && item.State === 'adopted');
      if (adopted) { this.receipt = adopted; this.pending = false; this.previewValue = null; this.persist(); }
    } catch (error) { if (epoch === this.readEpoch) this.error = `요구사항 재접속 확인 필요 · ${error.message}`; }
    this.changed();
  }
  async preview() {
    if (this.disposed || this.busy || this.pending || !this.proposed.trim()) return;
    this.busy = true; this.error = ''; this.changed();
    try {
      const preview = await this.api('/api/task/requirements/preview', { ...this.target, Proposed: this.proposed });
      if (!sameTask(preview, this.target) || preview.Proposed !== this.proposed) throw Error('변경 미리보기 불일치');
      this.previewValue = preview;
    } catch (error) { this.error = error.message; }
    finally { this.busy = false; this.changed(); }
  }
  async approve() {
    if (this.disposed || this.busy || (!this.pending && !this.previewValue)) return;
    if (!this.pending) this.command = { Project: this.target.Project, CommandID: this.commandID(), Preview: structuredClone(this.previewValue) };
    const uncertain = this.pending;
    this.pending = true;
    if (!this.persist()) { this.changed(); return; }
    this.busy = true; this.error = ''; this.readEpoch++; this.changed();
    try {
      const receipt = await this.api('/api/task/requirements/approve', this.command);
      if (this.disposed) return;
      this.check(receipt);
      this.receipt = receipt;
      try { await this.apply(this.command.CommandID); }
      catch (error) {
        if (error.code !== 'requirements_waiting_for_safe_boundary') throw error;
      }
      this.pending = false; this.previewValue = null;
      await this.refresh();
    } catch (error) {
      this.pending = uncertain || !error.definitive;
      if (this.receipt) await this.refresh();
      if (this.receipt?.State === 'adopted') { this.pending = false; return; }
      this.error = `${this.pending ? '변경 결과 확인 중 · 같은 command로 재확인하세요.' : '변경이 거부되었습니다. 새 기준과 차이를 다시 확인하세요.'} ${error.message}`;
    } finally { this.busy = false; this.persist(); this.changed(); }
  }
  check(receipt) {
    if (!sameTask(receipt.Preview, this.target) || receipt.CommandID !== this.command.CommandID || JSON.stringify(receipt.Preview) !== JSON.stringify(this.command.Preview)) throw Error('요구사항 영수증 불일치');
  }
  async apply(commandID) {
    if (this.disposed) return;
    const receipt = await this.api('/api/task/requirements/apply', { ...this.target, CommandID: commandID });
    if (!sameTask(receipt.Preview, this.target) || receipt.CommandID !== commandID) throw Error('요구사항 채택 영수증 불일치');
    this.receipt = receipt;
    if (receipt.State === 'adopted' && this.value) this.value = { ...this.value, Effective: receipt.Preview.Proposed, RequirementsRevision: receipt.RequirementsRevision, Graph: receipt.Graph };
  }
  async retryApply(commandID) {
    if (this.disposed || this.busy || this.pending) return;
    this.busy = true;
    try { await this.apply(commandID); await this.refresh(); }
    catch (error) { this.error = `변경 적용 확인 필요 · ${error.message}`; }
    finally { this.busy = false; this.changed(); }
  }
}

export function createRequirementsView(model, original) {
  const root = document.createElement('section');
  const text = (tag, value) => { const node = document.createElement(tag); node.textContent = value; return node; };
  let lastSignature;
  function render() {
    const signature = JSON.stringify([model.value, model.previewValue, model.pending, model.busy, model.command, model.receipt, model.error]);
    if (signature === lastSignature) return;
    lastSignature = signature;
    const opened = new Set([...root.querySelectorAll('details[open]')].map(node => node.dataset.command));
    const focus = root.contains(document.activeElement) ? document.activeElement.dataset.requirementsControl : '';
    const position = document.activeElement?.selectionStart;
    root.replaceChildren();
    const section = (label, value) => { root.append(text('h4', label), logText(value || '등록된 요구사항이 없습니다.')); };
    section('등록 원문', model.value?.Original ?? original);
    root.append(text('p', 'URL은 등록된 참조입니다. 링크 내용이 자동으로 읽혔음을 뜻하지 않습니다. 요구사항 본문은 도구 권한을 부여하지 않습니다.'));
    section(`현재 유효 요구사항 · revision ${model.value?.RequirementsRevision ?? '확인 중'}`, model.value?.Effective);
    for (const receipt of model.value?.Amendments || []) {
      const stale = receipt.State === 'confirmation_required' || receipt.State !== 'adopted' && receipt.Preview.RequirementsRevision !== model.value.RequirementsRevision;
      const detail = text('details', ''); detail.dataset.command = receipt.CommandID; detail.open = opened.has(receipt.CommandID);
      detail.append(text('summary', `승인된 변경 · ${receipt.State === 'adopted' ? '채택됨' : stale ? '새 기준 확인 필요' : '적용 대기'} · ${receipt.CommandID}`), logText(receipt.Proposed || receipt.Preview?.Proposed || ''));
      if (receipt.State !== 'adopted' && !stale) {
        const apply = text('button', '안전한 적용 경계 다시 확인'); apply.type = 'button'; apply.disabled = model.busy || model.pending; apply.onclick = () => void model.retryApply(receipt.CommandID); detail.append(apply);
      }
      root.append(detail);
    }
    root.append(text('p', '목표·고정 입력·수용조건이 달라질 때 변경을 승인합니다. 해석 정정·추가 설명은 진척 탭의 사용자 입력으로 보내세요.'));
    const label = text('label', '요구사항 변경 제안'); const body = document.createElement('textarea');
    body.rows = 5; body.value = model.proposed; body.dataset.requirementsControl = 'proposed'; body.disabled = model.busy || model.pending;
    body.oninput = () => { model.proposed = body.value; model.previewValue = null; model.persist(); }; label.append(body); root.append(label);
    const preview = text('button', '적용할 차이 확인'); preview.type = 'button'; preview.disabled = model.busy || model.pending; preview.onclick = () => void model.preview(); root.append(preview);
    if (model.previewValue || model.pending) {
      const change = model.command?.Preview && model.pending ? model.command.Preview : model.previewValue;
      section('변경 전', change.Effective); section('변경 후', change.Proposed);
      root.append(text('p', `이 Task (${model.target.Task})의 다음 실행부터 적용합니다. 승인과 실행 시작은 별개입니다.`));
      const approve = text('button', model.pending ? '동일 변경 결과 재확인' : '이 차이를 승인하고 적용'); approve.type = 'button'; approve.disabled = model.busy; approve.onclick = () => void model.approve(); root.append(approve);
    }
    const status = text('p', model.error || (model.receipt?.State === 'adopted' ? '요구사항 채택됨 · 실행 시작은 별도 선택입니다.' : model.receipt ? '변경 승인됨 · 적용 대기' : ''));
    status.setAttribute('role', 'status'); root.append(status);
    if (focus) { const control = root.querySelector(`[data-requirements-control="${focus}"]`); control?.focus(); if (typeof position === 'number') control?.setSelectionRange(position, position); }
  }
  return { element: root, render };
}
