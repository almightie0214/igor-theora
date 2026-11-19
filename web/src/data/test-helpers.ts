import type { Fetch } from './api';
import type { EventStream } from './events';
import type { BaseMessage, LogRun } from './types';

export function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(yes => { resolve = yes; });
  return { promise, resolve };
}
export class Requests {
  calls: { path: string; init: RequestInit; reply: (body: unknown, status?: number) => void }[] = [];
  fetch: Fetch = (path, init) => {
    const result = deferred<Response>();
    this.calls.push({ path, init, reply: (body, status = 200) => result.resolve(new Response(JSON.stringify(body), { status })) });
    return result.promise;
  };
}
export class Stream extends EventTarget implements EventStream {
  closed = false;
  constructor(readonly path: string) { super(); }
  close() { this.closed = true; }
  emit(name: string, data: unknown) { this.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(data) })); }
}
export class VisibilityState extends EventTarget {
  hidden = false;
  show(visible: boolean) { this.hidden = !visible; this.dispatchEvent(new Event('visibilitychange')); }
}
export const base = (project = 'A', after = 50): BaseMessage => ({ sources: [{ project, current: project === 'A', after,
  snapshot: { project: { id: project, name: project }, engine: { state: 'running', pid: 1 },
    tasks: [{ goal: 'g', id: 't', seq: 1, title: 'First' }, { goal: 'g2', id: 't', seq: 2 }],
    goals: [{ id: 'g', seq: 1 }], graph_tasks: [], finished: { rev: 'one', goals: 1 } } }] });
export const runs = (seqs: number[], open = true): readonly LogRun[] => [{ run: 1, open, events: seqs.map(seq => ({ seq, text: String(seq) })) }];
