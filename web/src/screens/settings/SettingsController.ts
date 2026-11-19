import type { ApiClient } from '../../data';
import type { FormDraft, SaveEntry, SaveSpec, SettingsData, SettingsSnapshot } from './types';

/** Owns the settings write queue. Only successful writers link revision baselines. */
export class SettingsController {
  private raw: SettingsData | null = null;
  private external = new Set<Promise<unknown>>();
  savedData = () => this.raw;
  async track<T>(work: Promise<T>): Promise<T> {
    this.external.add(work);
    try { const result = await work; this.writeSerial++; return result; }
    finally { this.external.delete(work); this.consumeRefresh(); }
  }
  private saves = new Map<string, SaveEntry>();
  private forms = new Map<string, FormDraft>();
  private queue = new Set<string>();
  private listeners = new Set<() => void>();
  private timer?: ReturnType<typeof setTimeout>;
  private active?: Promise<void>;
  private readSerial = 0;
  private visible = true;
  private reads = new Map<string, { promise: Promise<SettingsData>; writes: number }>();
  setVisible(visible: boolean) { this.visible = visible; }
  private writeSerial = 0;
  private refreshDeferred = false;
  private refreshRequest?: Promise<void>;
  invalidate() { this.refreshDeferred = true; this.consumeRefresh(); }
  private paused = false;
  private state: SettingsSnapshot = { data: null, loading: false, error: '', conflict: 0, saves: this.saves, forms: this.forms };

  constructor(readonly api: ApiClient) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  private emit(patch: Partial<SettingsSnapshot> = {}) {
    let data = this.raw;
    if (data) for (const entry of this.saves.values()) data = entry.apply?.(data, entry.payload) ?? data;
    this.state = { ...this.state, ...patch, data, saves: new Map(this.saves), forms: new Map(this.forms) };
    this.listeners.forEach(listener => listener());
  }
  refresh(force = false, profiles = false): Promise<void> {
    if (!this.visible || !force && (this.active || this.external.size || this.queue.size || this.paused)) {
      this.refreshDeferred = true;
      return Promise.resolve();
    }
    if (this.refreshRequest) return this.refreshRequest;
    this.refreshDeferred = false;
    this.refreshRequest = this.fetchSettings(profiles);
    return this.refreshRequest;
  }
  private async fetchSettings(profiles: boolean) {
    const serial = ++this.readSerial;
    const read = this.readSettings(profiles ? '/api/settings?profiles=1' : '/api/settings');
    this.emit({ loading: true });
    try {
      const data = await read.promise;
      if (serial !== this.readSerial) return;
      if (read.writes !== this.writeSerial) { this.refreshDeferred = true; return; }
      this.raw = data;
      this.emit({ error: '', checkedAt: new Date().toISOString() });
    } catch (error) {
      if (serial === this.readSerial) this.emit({ error: message(error) });
    } finally {
      if (serial === this.readSerial) this.emit({ loading: false });
      this.refreshRequest = undefined;
      this.consumeRefresh();
    }
  }
  private readSettings(path: string) {
    const current = this.reads.get(path);
    if (current) return current;
    const promise = this.api.get<SettingsData>(path).finally(() => { this.reads.delete(path); });
    const read = { promise, writes: this.writeSerial };
    this.reads.set(path, read);
    return read;
  }
  private consumeRefresh() {
    if (!this.refreshDeferred || !this.visible || this.active || this.external.size || this.queue.size || this.paused || this.refreshRequest) return;
    this.refreshDeferred = false;
    void this.refresh();
  }
  form<T>(id: string): (FormDraft & { value: T }) | undefined {
    return this.forms.get(id) as (FormDraft & { value: T }) | undefined;
  }
  edit<T>(id: string, value: T) {
    const prior = this.forms.get(id);
    if (this.saves.get(id)?.phase === 'error') this.clear(id);
    this.forms.set(id, { value, base: prior?.base ?? this.raw?.revision ?? '', generation: (prior?.generation ?? 0) + 1 });
    this.emit();
  }
  async cancelForm(id: string) {
    const draft = this.forms.get(id), serial = this.writeSerial;
    try {
      const data = await this.readSettings('/api/settings').promise;
      if (this.forms.get(id) !== draft || this.writeSerial !== serial) return;
      this.readSerial++;
      this.raw = data; this.forms.delete(id); this.clear(id);
      this.emit({ error: '', checkedAt: new Date().toISOString() });
    } catch (failure) { this.emit({ error: message(failure) }); }
  }
  clearForm(id: string, generation?: number) {
    if (generation !== undefined && this.forms.get(id)?.generation !== generation) return;
    this.forms.delete(id);
    this.emit();
  }
  dirty = () => !!(this.active || this.external.size || this.saves.size || this.forms.size);
  clear(id: string) {
    this.queue.delete(id); this.saves.delete(id);
    this.writeSerial++;
    if (!this.queue.size) this.clearTimer();
    this.emit(); this.consumeRefresh();
  }
  schedule(id: string, spec: SaveSpec, error = '', delay = 500) {
    this.clearTimer();
    const base = this.forms.get(id)?.base ?? this.saves.get(id)?.base ?? this.raw?.revision ?? '';
    const entry: SaveEntry = { ...spec, base, phase: error ? 'invalid' : 'pending', error };
    this.saves.set(id, entry); this.writeSerial++;
    if (error) this.queue.delete(id); else this.queue.add(id);
    this.emit();
    if (this.queue.size && !this.paused) this.timer = setTimeout(() => { this.timer = undefined; void this.flush(); }, delay);
    this.consumeRefresh();
  }
  retry(id: string) {
    const entry = this.saves.get(id);
    if (entry?.phase !== 'error') return;
    this.schedule(id, entry, '', 0);
  }
  setPaused(paused: boolean) {
    this.paused = paused;
    if (paused) this.clearTimer();
    else { void this.flush(); this.consumeRefresh(); }
  }
  private clearTimer() {
    clearTimeout(this.timer); this.timer = undefined;
  }
  flush = async (): Promise<void> => {
    this.clearTimer();
    if (this.external.size) await Promise.allSettled([...this.external]);
    if (this.active) { await this.active; return this.flush(); }
    if (this.paused || !this.queue.size) { this.consumeRefresh(); return; }
    const work = this.drain();
    this.active = work;
    try { await work; }
    finally { this.active = undefined; this.consumeRefresh(); }
  };
  private async drain() {
    while (this.queue.size && !this.paused && !this.timer) {
      const id = this.queue.values().next().value!;
      this.queue.delete(id);
      const entry = this.saves.get(id);
      if (entry) await this.send(id, entry);
    }
  }
  private async send(id: string, entry: SaveEntry) {
    const sentForm = this.forms.get(id);
    try {
      if (entry.confirm) {
        const accepted = await entry.confirm();
        if (this.saves.get(id) !== entry) return;
        if (!accepted) { entry.phase = 'invalid'; this.emit(); return; }
      }
      entry.phase = 'saving'; this.emit();
      const payload = { ...entry.payload, ...(entry.revision ? { revision: entry.base } : {}) };
      const result = await this.api.post(entry.path, payload);
      this.accept(id, entry, result);
    } catch (error) {
      const conflict = (error as { status?: number }).status === 409;
      if (conflict) {
        if (this.saves.get(id) === entry) { entry.phase = 'conflict'; entry.error = message(error); }
        this.blockRevisionQueue(message(error));
        if (this.saves.get(id) === entry && this.forms.get(id) === sentForm
          && !['/settings/retro', '/judge/enabled'].includes(entry.path)) await this.reloadConflict(id);
        return;
      }
      if (this.saves.get(id) !== entry) return;
      entry.phase = 'error'; entry.error = message(error); this.emit();
    }
  }
  private accept(id: string, entry: SaveEntry, result: Record<string, unknown>) {
    this.writeSerial++;
    const before = result.previous_revision, after = result.revision;
    if (typeof before === 'string' && typeof after === 'string') this.linkRevision(before, after, entry);
    if (this.raw) this.raw = entry.apply?.(this.raw, entry.payload) ?? this.raw;
    const current = !result.snapshot_revision || result.snapshot_revision === after;
    if (current && this.raw) {
      for (const key of ['judge', 'retrieval', 'roles', 'roles_inherited', 'retro']) {
        if (result[key]) this.raw = { ...this.raw, [key]: result[key] };
      }
    } else this.refreshDeferred = true;
    if (this.saves.get(id) === entry) {
      this.saves.delete(id);
      entry.onSuccess?.(result);
    }
    this.emit();
  }
  linkRevision(before: string, after: string, sent?: SaveEntry) {
    for (const entry of this.saves.values()) if (entry !== sent && entry.base === before) entry.base = after;
    for (const [id, draft] of this.forms) if (draft.base === before) this.forms.set(id, { ...draft, base: after });
    if (this.raw?.revision === before) this.raw = { ...this.raw, revision: after };
    this.emit();
  }
  private blockRevisionQueue(error: string) {
    for (const [id, entry] of this.saves) {
      if (!entry.revision) continue;
      this.queue.delete(id);
      if (entry.phase !== 'invalid') { entry.phase = 'conflict'; entry.error = error; }
    }
    if (!this.queue.size) this.clearTimer();
    this.emit();
  }
  /** A field recovery discards only that field, and only after a successful read. */
  async reloadConflict(id: string) {
    if (!this.visible) return false;
    const entry = this.saves.get(id), draft = this.forms.get(id);
    const serial = ++this.readSerial;
    this.emit({ loading: true });
    try {
      const read = this.readSettings('/api/settings'), data = await read.promise;
      if (serial !== this.readSerial || read.writes !== this.writeSerial) return false;
      if (this.saves.get(id) !== entry || this.forms.get(id) !== draft) return false;
      this.raw = data;
      this.queue.delete(id); this.saves.delete(id); this.forms.delete(id);
      this.emit({ error: '', checkedAt: new Date().toISOString(), conflict: this.state.conflict + 1 });
      return true;
    } catch (failure) {
      if (serial === this.readSerial) this.emit({ error: message(failure) });
      return false;
    } finally { if (serial === this.readSerial) this.emit({ loading: false }); }
  }
}
export function message(error: unknown) { return error instanceof Error ? error.message : String(error); }
