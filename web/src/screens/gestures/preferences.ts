import { validatePreferences } from './recognition';
import type { Preferences } from './recognition';

type StorageAccess = () => Pick<Storage, 'getItem' | 'setItem'>;
export class GesturePreferences {
  private value: Preferences = { enabled: true, bindings: [
    { sequence: 'L', action: 'back' }, { sequence: 'R', action: 'forward' },
    { sequence: 'U', action: 'top' }, { sequence: 'D', action: 'bottom' },
  ] };
  private listeners = new Set<() => void>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private state = { revision: 0, pending: false, error: false, readError: false };
  private key: string;
  constructor(appWindow: boolean, private storage: StorageAccess = () => localStorage) {
    this.key = appWindow ? 'theora.gestures.app' : 'theora.gestures.browser';
    try {
      const saved = storage().getItem(this.key);
      if (saved !== null) this.value = validatePreferences(JSON.parse(saved));
    } catch { this.state = { ...this.state, readError: true }; }
  }
  read = (): Preferences => structuredClone(this.value);
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  private emit() { this.state = { ...this.state }; this.listeners.forEach(listener => listener()); }
  apply(value: unknown) {
    this.value = validatePreferences(value);
    this.state = { ...this.state, revision: this.state.revision + 1, pending: true };
    clearTimeout(this.timer);
    this.timer = setTimeout(this.save, 500);
    this.emit();
  }
  save = () => {
    clearTimeout(this.timer); this.timer = undefined;
    try {
      this.storage().setItem(this.key, JSON.stringify(this.value));
      this.state = { ...this.state, pending: false, error: false, readError: false };
    } catch { this.state = { ...this.state, pending: false, error: true }; }
    this.emit();
  };
  flush = async () => { if (this.state.pending) this.save(); };
  dirty = () => this.state.error;
}
