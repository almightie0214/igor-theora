import type { ReactNode } from 'react';

export type ToastKind = 'error' | 'success' | 'warning' | 'info';
export type ToastInput = {
  title: string; kind?: ToastKind; key?: string; description?: ReactNode;
  stay?: boolean; dismissible?: boolean; onClose?: () => void;
};
export type ToastNotice = ToastInput & { id: number; kind: ToastKind };
export type ToastClock = {
  now: () => number; set: (callback: () => void, ms: number) => unknown; clear: (timer: unknown) => void;
};
const defaultClock: ToastClock = {
  now: () => Date.now(), set: (fn, ms) => setTimeout(fn, ms),
  clear: timer => clearTimeout(timer as ReturnType<typeof setTimeout>),
};
type Lifetime = { left: number; until: number; timer?: unknown; pauses: Set<string> };

/** Lifetimes live outside the viewport: moving its DOM into a modal never restarts a toast. */
export class ToastStore {
  private next = 0;
  private notices: readonly ToastNotice[] = [];
  private listeners = new Set<() => void>();
  private lifetimes = new Map<number, Lifetime>();
  private pauses = new Set<string>();
  constructor(private clock: ToastClock = defaultClock) {}
  getSnapshot = () => this.notices;
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  show(input: ToastInput): number {
    const kind = input.kind ?? 'error';
    const old = this.notices.find(item => input.key ? item.key === input.key
      : kind === 'error' && item.kind === 'error' && !item.key && item.title === input.title);
    if (old) this.remove(old.id, false);
    const notice = { ...input, kind, id: ++this.next };
    this.notices = [...this.notices, notice];
    if (!input.stay && kind !== 'error') {
      this.lifetimes.set(notice.id, { left: 5000, until: 0, pauses: new Set(this.pauses) });
      this.resume(notice.id, '');
    }
    this.publish();
    return notice.id;
  }
  close(id: number) { this.remove(id, true); this.publish(); }
  closeKey(key: string) {
    this.notices.filter(item => item.key === key).forEach(item => this.remove(item.id, true));
    this.publish();
  }
  pause(id: number, reason: string) {
    const life = this.lifetimes.get(id);
    if (!life) return;
    if (life.timer !== undefined) {
      life.left = Math.max(0, life.until - this.clock.now());
      this.clock.clear(life.timer); life.timer = undefined;
    }
    life.pauses.add(reason);
  }
  resume(id: number, reason: string) {
    const life = this.lifetimes.get(id);
    if (!life) return;
    life.pauses.delete(reason);
    if (life.pauses.size || life.timer !== undefined) return;
    life.until = this.clock.now() + life.left;
    life.timer = this.clock.set(() => this.close(id), life.left);
  }
  pauseAll(reason: string) {
    this.pauses.add(reason);
    this.lifetimes.forEach((_, id) => this.pause(id, reason));
  }
  resumeAll(reason: string) {
    this.pauses.delete(reason);
    this.lifetimes.forEach((_, id) => this.resume(id, reason));
  }
  private remove(id: number, notify: boolean) {
    const notice = this.notices.find(item => item.id === id), life = this.lifetimes.get(id);
    if (life?.timer !== undefined) this.clock.clear(life.timer);
    this.lifetimes.delete(id);
    this.notices = this.notices.filter(item => item.id !== id);
    if (notify) notice?.onClose?.();
  }
  private publish() { this.listeners.forEach(fn => fn()); }
}
