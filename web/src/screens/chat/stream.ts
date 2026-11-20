import { t } from '../../app/language';
import { projectPath } from '../../data';
import type { EventFactory, EventStream } from '../../data/events';
import type { StreamEvent, StreamIdentity, StreamItem, StreamState } from './types';

const itemKey = (item: StreamItem) => JSON.stringify([item.request, item.attempt, item.kind, item.item]);
export function foldItems(before: readonly StreamItem[], events: readonly StreamEvent[], snapshot = false): readonly StreamItem[] {
  const items = new Map((snapshot ? [] : before).map(item => [itemKey(item), item]));
  for (const event of events) {
    const key = itemKey(event), old = items.get(key);
    if (event.op === 'reset') { items.delete(key); continue; }
    const text = snapshot || event.op === 'begin' ? event.text ?? '' : (old?.text ?? '') + (event.op === 'append' ? event.text ?? '' : '');
    items.set(key, { ...event, text, truncated: old?.truncated || event.truncated || event.op === 'truncated' });
  }
  return [...items.values()];
}

/** EventSource owns retries; closed connections are fenced even if callbacks arrive late. */
export class DesignStream {
  private state: StreamState = { seq: 0, items: [], status: '', done: false };
  private listeners = new Set<() => void>();
  private connection?: { stream: EventStream; live: boolean };
  constructor(readonly identity: StreamIdentity, private create: EventFactory, private terminal: () => void) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  close = () => {
    if (!this.connection) return;
    this.connection.live = false; this.connection.stream.close(); this.connection = undefined;
  };
  start = () => {
    if (this.connection || this.state.done) return this.close;
    const { chat, turn, run, project } = this.identity;
    this.publish({ status: t('실시간 응답 연결 중') });
    try {
      const stream = this.create(projectPath(`/api/design/stream/${chat}?turn=${turn}&run=${run}&after=${this.state.seq}`, project));
      const connection = { stream, live: true }; this.connection = connection;
      const valid = () => this.connection === connection && connection.live && !this.state.done;
      stream.addEventListener('open', () => { if (valid()) this.publish({ status: t('실시간 응답 · 미확정') }); });
      stream.addEventListener('error', () => {
        if (valid()) this.publish({ status: 'readyState' in stream && stream.readyState === 2
          ? t('실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요') : t('실시간 연결 끊김 · 재접속 중 (마지막 표시 유지)') });
      });
      for (const kind of ['snapshot', 'update', 'terminal']) stream.addEventListener(kind, event => {
        if (!valid() || !(event instanceof MessageEvent)) return;
        try { this.receive(kind, JSON.parse(String(event.data)), Number(event.lastEventId)); }
        catch { this.close(); this.publish({ status: t('실시간 응답을 읽지 못했습니다 · 화면을 새로고침하세요') }); }
      });
    } catch { this.publish({ status: t('실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요') }); }
    return this.close;
  };
  private receive(kind: string, value: Record<string, unknown>, seq: number) {
    const { chat, turn, run } = this.identity;
    if (kind === 'terminal') { this.finish(value); return; }
    if (value.chat !== chat || value.turn !== turn || value.run !== run || !Number.isSafeInteger(seq) || seq < 0) return;
    if (seq < this.state.seq || (kind === 'update' && seq === this.state.seq)) return;
    const events = (kind === 'snapshot' ? value.items : value.events) as StreamEvent[];
    if (!Array.isArray(events)) throw new Error('Invalid stream items');
    const accepted = kind === 'snapshot' ? events : events.filter(event => event.seq > this.state.seq && event.seq <= seq);
    this.publish({ seq, items: foldItems(this.state.items, accepted, kind === 'snapshot') });
  }
  private finish(value: Record<string, unknown>) {
    const terminalChat = value.chat as { id?: number } | undefined;
    const turns = value.turns as { id: number }[] | undefined;
    if (terminalChat?.id !== this.identity.chat || !turns?.some(item => item.id === this.identity.turn)) return;
    this.close();
    this.publish({ done: true, items: [], status: t('응답 종료 · 저장 상태 확인 중') });
    this.terminal();
  }
  private publish(next: Partial<StreamState>) { this.state = { ...this.state, ...next }; this.listeners.forEach(listener => listener()); }
}
