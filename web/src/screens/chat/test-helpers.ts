import type { StreamEvent } from './types';

export class ChatTestStream extends EventTarget {
  closed = false;
  readyState = 1;
  constructor(readonly path: string) { super(); }
  close() { this.closed = true; }
  emit(kind: string, seq: number, value: unknown) {
    this.dispatchEvent(new MessageEvent(kind, { lastEventId: String(seq), data: JSON.stringify(value) }));
  }
}
export const streamEvent = (seq: number, op: string, text = '', kind = 'reply', item = 0): StreamEvent => ({ seq, op, text, kind, item, request: 1, attempt: 1 });
