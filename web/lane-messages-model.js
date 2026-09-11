import { recoveryStore, storageMessage } from './recovery-store.js';
export class LaneMessageController {
  constructor(target, api, changed = () => {}, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { target: structuredClone(target), api, changed, commandID, entries: [], body: '', kind: 'note', status: 'idle', error: '', generation: 0 });
    this.recovery = recoveryStore('message', JSON.stringify(target));
    try {
      const saved = this.recovery.read();
      if (saved) {
        this.body = typeof saved.body === 'string' ? saved.body : '';
        this.kind = saved.kind || 'note';
        if (saved.command && Object.keys(target).every(k => saved.command[k] === target[k])) {
          this.command = saved.command; this.status = 'pending';
        }
      }
    } catch { this.error = storageMessage; }
  }
  persist() {
    try { this.recovery.write({ body:this.body, kind:this.kind, command:this.status === 'pending' ? this.command : null }); return true; }
    catch { this.error = storageMessage; return false; }
  }
  dispose() { this.generation++; }
  async submit() {
    if (this.busy || (this.status === 'accepted' && this.body === this.command.Body && this.kind === this.command.Kind)) return;
    const unresolved = this.status === 'pending';
    if (!unresolved) {
      if (!this.body.trim() || new TextEncoder().encode(this.body).length > 16384) { this.error = '메시지는 1–16384 UTF-8 bytes여야 합니다.'; this.changed(); return; }
      this.command = { ...this.target, Command: this.commandID(), Kind: this.kind, Body: this.body };
      this.receipt = undefined;
    }
    this.status = 'pending';
    if (!this.persist()) { this.changed(); return; }
    this.busy = true; this.error = ''; this.changed();
    const generation = this.generation;
    try {
      const receipt = await this.api('/api/run/messages/submit', structuredClone(this.command));
      if (generation !== this.generation) return;
      if (!this.matchesCommand(receipt)) throw Error('receipt identity 불일치');
      this.mergeReceipts([receipt]);
    } catch (error) {
      if (generation === this.generation && this.status !== 'accepted') {
        // Query evidence survives a late failed submit/retry. A retry's HTTP
        // rejection cannot disprove an earlier uncertain commit.
        this.status = unresolved || !error.definitive ? 'pending' : 'rejected';
        this.error = this.status === 'pending'
          ? `접수 미확정 · ${error.message} · 동일 command로 재확인하세요.`
          : `요청 거부 · ${error.message} · 입력을 수정하고 명시적으로 새 제출할 수 있습니다.`;
      }
    }
    finally { if (generation === this.generation) { this.busy = false; this.persist(); this.changed(); } }
  }
  matchesCommand(receipt) {
    return this.command && receipt?.Run === this.target.Agent && receipt.Command === this.command.Command && receipt.Body === this.command.Body && receipt.Kind === this.command.Kind;
  }
  mergeReceipts(receipts) {
    const entries = new Map(this.entries.map(e => [e.Sequence, e]));
    const commands = new Map(this.entries.map(e => [e.Command, e.Sequence]));
    for (const receipt of receipts) {
      if (receipt?.Run !== this.target.Agent || !Number.isSafeInteger(receipt.Sequence) || receipt.Sequence < 1 || !['waiting', 'invocation_received', 'rejected'].includes(receipt.State)) throw Error('receipt identity 불일치');
      if (receipt.Command === this.command?.Command && !this.matchesCommand(receipt)) throw Error('receipt identity 불일치');
      const old = entries.get(receipt.Sequence);
      if ((commands.has(receipt.Command) && commands.get(receipt.Command) !== receipt.Sequence) || (old && ['Run', 'Command', 'Kind', 'Body'].some(key => old[key] !== receipt[key]))) throw Error('receipt identity 불일치');
      // Sequence identifies immutable journal data, not a delivery-change cursor.
      // The owner only transitions waiting to one immutable delivery outcome.
      if (!old || old.State === 'waiting') entries.set(receipt.Sequence, receipt);
      commands.set(receipt.Command, receipt.Sequence);
    }
    // Validate the whole page before publishing any evidence. Reconnect reads
    // from zero but absence from a page never deletes append-only journal data.
    this.entries = [...entries.values()].sort((a, b) => a.Sequence - b.Sequence);
    const current = this.entries.find(e => this.matchesCommand(e));
    if (current) { this.receipt = current; this.status = 'accepted'; this.error = ''; this.persist(); }
  }
  async refresh(more = false) {
    if (this.loading) return;
    this.loading = true; this.error = ''; this.changed();
    const generation = this.generation;
    try {
      const page = await this.api('/api/run/messages/query', { ...this.target, After: more ? this.next : 0, Limit: 100 });
      if (generation !== this.generation) return;
      if (page.Run !== this.target.Agent || !Array.isArray(page.Entries) || page.Entries.some(e => e.Run !== this.target.Agent)) throw Error('message Run identity 불일치');
      this.mergeReceipts(page.Entries);
      this.next = page.Next; this.more = page.More;
    } catch (error) { if (generation === this.generation) this.error = `메시지 조회 실패 / stale · ${error.message}`; }
    finally { if (generation === this.generation) { this.loading = false; this.changed(); } }
  }
}

export function messageState(receipt) {
  if (receipt.State === 'rejected' && receipt.Reason === 'run_closed') return '전달 거부 · 실행이 이미 종료되었습니다. 진행 중인 실행을 선택하세요.';
  if (receipt.State === 'rejected' && receipt.Reason === 'flow_new_admission_required') return '전달 거부 · 목표·입력·권한 변경은 별도로 승인해야 합니다.';
  const labels = { waiting: '메모 접수 · 전달 대기', invocation_received: '응답 준비에 반영됨 · 원격 전달 결과는 미확인', rejected: '전달 거부 · 실행 상태와 별도 승인 필요 여부를 확인하세요.' };
  return labels[receipt.State] || '상태를 확인할 수 없습니다. 새로고침하세요.';
}
