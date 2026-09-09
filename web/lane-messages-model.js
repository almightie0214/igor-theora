export class LaneMessageController {
  constructor(target, api, changed = () => {}, commandID = () => crypto.randomUUID()) {
    Object.assign(this, { target: structuredClone(target), api, changed, commandID, entries: [], body: '', kind: 'note', status: 'idle', error: '', generation: 0 });
  }
  dispose() { this.generation++; }
  async submit() {
    if (this.busy || (this.status === 'accepted' && this.body === this.command.Body && this.kind === this.command.Kind)) return;
    const unresolved = this.status === 'pending';
    if (!unresolved) {
      if (!this.body.trim() || new TextEncoder().encode(this.body).length > 16384) { this.error = '메시지는 1–16384 UTF-8 bytes여야 합니다.'; this.changed(); return; }
      this.command = { ...this.target, Command: this.commandID(), Kind: this.kind, Body: this.body };
    }
    this.status = 'pending'; this.busy = true; this.error = ''; this.changed();
    const generation = this.generation;
    try {
      const receipt = await this.api('/api/run/messages/submit', structuredClone(this.command));
      if (generation !== this.generation) return;
      if (receipt.Run !== this.target.Agent || receipt.Command !== this.command.Command || receipt.Body !== this.command.Body || receipt.Kind !== this.command.Kind || !['waiting', 'invocation_received', 'rejected'].includes(receipt.State)) throw Error('receipt identity 불일치');
      this.receipt = receipt; this.status = 'accepted';
      this.entries = [...new Map([...this.entries, receipt].map(e => [e.Sequence, e])).values()];
    } catch (error) {
      if (generation === this.generation) {
        // A retry's HTTP rejection cannot disprove an earlier uncertain commit.
        this.status = unresolved || !error.definitive ? 'pending' : 'rejected';
        this.error = this.status === 'pending'
          ? `접수 미확정 · ${error.message} · 동일 command로 재확인하세요.`
          : `요청 거부 · ${error.message} · 입력을 수정하고 명시적으로 새 제출할 수 있습니다.`;
      }
    }
    finally { if (generation === this.generation) { this.busy = false; this.changed(); } }
  }
  async refresh(more = false) {
    if (this.loading) return;
    this.loading = true; this.error = ''; this.changed();
    const generation = this.generation;
    try {
      const page = await this.api('/api/run/messages/query', { ...this.target, After: more ? this.next : 0, Limit: 100 });
      if (generation !== this.generation) return;
      if (page.Run !== this.target.Agent || !Array.isArray(page.Entries) || page.Entries.some(e => e.Run !== this.target.Agent)) throw Error('message Run identity 불일치');
      this.entries = [...new Map([...(more ? this.entries : []), ...page.Entries].map(e => [e.Sequence, e])).values()];
      this.next = page.Next; this.more = page.More;
    } catch (error) { if (generation === this.generation) this.error = `메시지 조회 실패 / stale · ${error.message}`; }
    finally { if (generation === this.generation) { this.loading = false; this.changed(); } }
  }
}

export function messageState(receipt) {
  const labels = { waiting: 'journal 접수 · 전달 대기', invocation_received: '로컬 invocation 수신 · 원격 전달/실행 성공은 미확정', rejected: '전달 거부' };
  return `${labels[receipt.State] || '상태 미확인'}${receipt.Invocation ? ` · ${receipt.Invocation}` : ''}${receipt.Reason ? ` · ${receipt.Reason}` : ''}`;
}
