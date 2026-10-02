import { recoveryStore, storageMessage } from './recovery-store.js';

const sameTask = (left, right) => ['Project', 'Goal', 'Task'].every(key => left?.[key] === right?.[key]);
const terminal = receipt => receipt.State === 'invocation_received' || receipt.State === 'rejected';
export function taskInputState(receipt, candidates) {
  if (receipt.State === 'invocation_received') return '호출 입력에 포함 · provider 수신·이행·성공을 뜻하지 않습니다.';
  if (receipt.State === 'rejected') return '저장됨 · 대상 확인 필요';
  if (candidates?.length > 1 && !receipt.Target && !receipt.SelectedTarget) return '저장됨 · 대상 확인 필요';
  if (candidates?.length === 1) return '저장됨 · 주입 대기';
  return receipt.Reason === 'target_ambiguous' ? '저장됨 · 대상 확인 필요' : receipt.Run ? '저장됨 · 주입 대기' : '저장됨 · 실행 대기';
}

// Task drafts and uncertain command identities outlive a selected Run or view.
export class TaskInputController {
  constructor(target, api, changed = () => {}, scope, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { target: structuredClone(target), api, changed, scope, commandID, body: '', entries: [], status: 'idle', error: '', queryError: '', readEpoch: 0 });
    this.recovery = recoveryStore('task-input', JSON.stringify(target));
    try {
      const saved = this.recovery.read();
      this.targetCommand = sameTask(saved?.targetCommand, target) ? saved.targetCommand : null;
      this.body = saved?.body || ''; this.selectedTarget = saved?.selectedTarget || '';
      if (saved?.command && sameTask(saved.command, target)) {
        this.command = saved.command; this.status = 'pending'; this.continuation = saved.continuation;
      }
    } catch { this.error = storageMessage; }
  }
  dispose() { this.disposed = true; this.readEpoch++; this.changed = () => {}; }
  persist() {
    if (this.disposed) return false;
    try { this.recovery.write({ body: this.body, selectedTarget: this.selectedTarget, targetCommand: this.targetCommand, command: this.status === 'pending' || this.continuation ? this.command : null, continuation: this.continuation }); return true; }
    catch { this.error = storageMessage; return false; }
  }
  async refresh(more = false) {
    if (this.disposed) return;
    if (this.loading) { this.refreshAgain = true; return; }
    this.loading = true; const epoch = this.readEpoch;
    try {
      const page = await this.api('/api/task/messages/query', { ...this.target, After: more ? this.next : 0, Limit: 100 });
      if (epoch !== this.readEpoch) return;
      if (!sameTask(page, this.target) || !Array.isArray(page.Entries)) throw Error('입력 조회 identity 불일치');
      this.merge(page.Entries); this.candidates = page.Candidates || []; this.next = page.Next; this.more = page.More; this.queryError = '';
    } catch (error) { if (epoch === this.readEpoch) this.queryError = `입력 접수 상태 조회 실패 · 재접속 확인 필요 · ${error.message}`; }
    finally { this.loading = false; this.changed(); if (this.refreshAgain) { this.refreshAgain = false; await this.refresh(); } }
  }
  matches(receipt) {
    return sameTask(receipt, this.target) && receipt.Command === this.command?.Command && receipt.Body === this.command.Body && receipt.RequirementsRevision === this.command.RequirementsRevision && (receipt.Target || '') === (this.command.Target || '');
  }
  merge(receipts) {
    const entries = new Map(this.entries.map(item => [item.Command, item]));
    for (const receipt of receipts) {
      if (!sameTask(receipt, this.target) || !Number.isSafeInteger(receipt.Sequence) || receipt.Sequence < 1 || !['waiting', 'invocation_received'].includes(receipt.State)) throw Error('입력 영수증 identity 불일치');
      const old = entries.get(receipt.Command);
      if (old && ['Body', 'Sequence', 'RequirementsRevision', 'Target'].some(key => old[key] !== receipt[key])) throw Error('입력 원문 identity 불일치');
      if (receipt.Command === this.command?.Command && !this.matches(receipt)) throw Error('입력 command 불일치');
      if (!old || !terminal(old)) entries.set(receipt.Command, receipt);
    }
    this.entries = [...entries.values()].sort((a, b) => a.Sequence - b.Sequence);
    const receipt = this.entries.find(item => this.matches(item));
    if (receipt) {
      if (this.status === 'pending' && !this.continuation) this.error = '';
      this.receipt = receipt; this.status = 'accepted';
    }
    this.persist();
  }
  async submit(revision, resume = false, shown) {
    if (this.disposed || this.busy) return;
    const unresolved = this.status === 'pending';
    if (!unresolved && !(this.status === 'accepted' && this.continuation)) {
      if (!this.body.trim() || new TextEncoder().encode(this.body).length > 16384) { this.error = '입력은 1–16384 UTF-8 bytes여야 합니다.'; this.changed(); return; }
      if (revision === undefined) { this.error = '현재 요구사항을 확인한 뒤 보내세요.'; this.changed(); return; }
      if (this.status === 'accepted' && this.command?.Body === this.body && !resume) return;
      this.command = { ...this.target, Command: this.commandID(), Body: this.body, RequirementsRevision: String(revision), Target: this.selectedTarget || '' };
      this.continuation = resume ? { commandID: this.commandID(), shown: shown || this.scope?.capture(this.scopeTarget) } : null;
      this.resumeStatus = ''; this.receipt = null; this.status = 'pending';
    }
    if (!this.persist()) { this.changed(); return; }
    this.busy = true; this.error = ''; this.changed();
    let continuing = false;
    try {
      if (this.status !== 'accepted') {
        const receipt = await this.api('/api/task/messages/submit', structuredClone(this.command));
        if (this.disposed) return;
        if (!this.matches(receipt)) throw Error('입력 영수증 불일치');
        this.merge([receipt]);
      }
      if (this.continuation) { continuing = true; await this.continue(); }
    } catch (error) {
      if (this.disposed || this.status === 'accepted' && !continuing) return;
      if (this.status !== 'accepted') this.status = unresolved || !error.definitive ? 'pending' : 'rejected';
      this.error = `${this.status === 'accepted' ? '저장됨, 재개되지 않음' : this.status === 'pending' ? '전송 확인 중 · 같은 입력 ID로 재확인하세요' : '입력 요청 거부'} · ${error.message}`;
    } finally { this.busy = false; this.persist(); this.changed(); }
  }
  async selectTarget(messageCommand, target) {
    if (this.disposed || this.selecting) return;
    const uncertain = !!this.targetCommand;
    this.targetCommand ||= { ...this.target, Command: this.commandID(), MessageCommand: messageCommand, Target: target, ExpectedSelection: this.entries.find(item => item.Command === messageCommand)?.SelectedTargetCommand || '' };
    if (!this.persist()) { this.changed(); return; }
    this.selecting = true; this.readEpoch++;
    try {
      const receipt = await this.api('/api/task/messages/target', structuredClone(this.targetCommand));
      if (this.disposed) return;
      if (receipt.Command !== this.targetCommand.Command || receipt.MessageCommand !== this.targetCommand.MessageCommand || receipt.Target !== this.targetCommand.Target || receipt.ExpectedSelection !== this.targetCommand.ExpectedSelection) throw Error('대상 선택 영수증 불일치');
      const entry = this.entries.find(item => item.Command === receipt.MessageCommand);
      if (entry) Object.assign(entry, { SelectedTarget: receipt.Target, SelectedTargetCommand: receipt.Command });
      this.targetCommand = null; this.error = ''; await this.refresh();
    } catch (error) { if (!uncertain && error.definitive) this.targetCommand = null; this.error = `대상 선택 결과 확인 필요 · ${error.message}`; }
    finally { this.selecting = false; this.persist(); this.changed(); }
  }
  get scopeTarget() { return { kind: 'task', goal: this.target.Goal, task: this.target.Task }; }
  async continue() {
    if (this.disposed) return;
    if (!this.scope || !this.continuation.shown) throw Error('재개 owner 상태를 다시 확인하세요.');
    const id = this.continuation.commandID;
    if (this.scope.command.payload?.CommandID === id && this.scope.command.state === 'pending') await this.scope.retry();
    else if (this.scope.command.payload?.CommandID !== id) await this.scope.start(this.scopeTarget, 'exact', this.continuation);
    const result = this.scope.command;
    if (result.payload?.CommandID === id && result.state === 'accepted') { this.continuation = null; this.resumeStatus = '입력 저장됨 · Start 영수증 확인됨'; }
    else {
      this.resumeStatus = '저장됨, 재개되지 않음';
      if (result.state !== 'pending') this.continuation = null;
      throw Error(result.reason || '재개 결과를 같은 Start command로 확인하세요.');
    }
  }
}
