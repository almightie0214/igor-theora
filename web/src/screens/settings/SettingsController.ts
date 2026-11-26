import type { ApiClient } from '../../data';
import type { FormDraft, ModelCatalog, ModelsSnapshot, SaveEntry, SaveSpec, SettingsData, SettingsSnapshot } from './types';

type ReadAction = { current: () => boolean; commit: () => void };
type SettingsRead = { promise: Promise<SettingsData>; writes: number; users: number; profiles: boolean; serial: number };

const catalogKeys = (catalog: ModelCatalog | null | undefined) => Object.entries(catalog ?? {})
  .flatMap(([provider, items]) => Array.isArray(items) ? items.map(item => `${provider}:${item.id}`) : []);
function connectedProvidersKey(data: SettingsData | null): string | null {
  if (!data || !Array.isArray(data.accounts)) return null;
  const connected = new Set<string>();
  for (const account of data.accounts) if (account.connected) connected.add(account.provider);
  return [...connected].sort().join('\0');
}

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
  private nextGeneration = 0;
  private queue = new Set<string>();
  private sending = new Set<string>();
  private listeners = new Set<() => void>();
  private timer?: ReturnType<typeof setTimeout>;
  private active?: Promise<void>;
  private visible = true;
  private reading?: SettingsRead;
  private latestRead?: SettingsRead;
  private readSerial = 0;
  private connectedProviders: string | null = null;
  private modelsData: ModelCatalog | null = null;
  private modelsRequested = false;
  private modelsDeferred = false;
  private modelsDeferredMarkNew = false;
  private modelsReading?: Promise<void>;
  setVisible(visible: boolean) {
    this.visible = visible;
    if (!visible) this.refreshProfiles = false;
    if (visible) this.consumeModels();
  }
  private writeSerial = 0;
  private refreshDeferred = false;
  private refreshProfiles = false;
  invalidate(profiles = false) {
    this.refreshDeferred = true;
    if (profiles) this.refreshProfiles = true;
    this.consumeRefresh();
  }
  private paused = false;
  private state: SettingsSnapshot = {
    data: null, loading: false, error: '', conflict: 0, saves: this.saves, forms: this.forms,
    models: { data: null, loading: false, error: '', newKeys: new Set() },
  };

  constructor(readonly api: ApiClient) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  private entryProjected(entry: SaveEntry | undefined) {
    return !!entry && !(entry.revertOnError && (entry.phase === 'error' || entry.phase === 'invalid'));
  }
  private emit(patch: Partial<SettingsSnapshot> = {}) {
    let data = this.raw;
    if (data) for (const entry of this.saves.values()) {
      if (!this.entryProjected(entry)) continue;
      data = entry.apply?.(data, entry.payload) ?? data;
    }
    this.state = { ...this.state, ...patch, data, saves: new Map(this.saves), forms: new Map(this.forms) };
    this.listeners.forEach(listener => listener());
  }
  refresh(force = false, profiles = false): Promise<void> {
    if (!this.visible || !force && (this.active || this.external.size || this.queue.size || this.paused)) {
      this.refreshDeferred = true;
      if (profiles && this.visible) this.refreshProfiles = true;
      return Promise.resolve();
    }
    return this.readSettings(profiles).then(() => {});
  }
  private async readSettings(profiles = false, action?: ReadAction): Promise<boolean> {
    if (!this.visible) { this.refreshDeferred = true; return false; }
    return this.consumeRead(this.acquireRead(profiles), action);
  }
  private async consumeRead(read: SettingsRead, action?: ReadAction): Promise<boolean> {
    try {
      const data = await read.promise;
      if (read.serial !== this.readSerial) return this.followRead(action);
      if (read.writes !== this.writeSerial) { this.refreshDeferred = true; return false; }
      if (action && !action.current()) return false;
      const previousConnected = this.connectedProviders;
      const nextConnected = connectedProvidersKey(data);
      this.raw = data;
      if (nextConnected !== null) this.connectedProviders = nextConnected;
      action?.commit();
      this.emit({ error: '', checkedAt: new Date().toISOString() });
      if (previousConnected !== null && nextConnected !== null && previousConnected !== nextConnected) this.invalidateModels();
      return true;
    } catch (error) {
      if (read.serial !== this.readSerial) return this.followRead(action);
      this.emit({ error: message(error) });
      return false;
    } finally {
      // Keep the read occupied until every joined consumer has committed its fields.
      if (--read.users === 0 && this.reading === read) {
        this.reading = undefined;
        this.emit({ loading: false });
        this.consumeRefresh();
      }
    }
  }
  private followRead(action?: ReadAction): Promise<boolean> | false {
    if (!action || !action.current() || !this.latestRead) return false;
    this.latestRead.users++;
    return this.consumeRead(this.latestRead, action);
  }
  private acquireRead(profiles: boolean) {
    if (this.reading && (!profiles || this.reading.profiles)) { this.reading.users++; return this.reading; }
    const path = profiles ? '/api/settings?profiles=1' : '/api/settings';
    const read = { promise: this.api.get<SettingsData>(path), writes: this.writeSerial, users: 1, profiles, serial: ++this.readSerial };
    this.reading = read; this.latestRead = read;
    this.refreshDeferred = false;
    this.refreshProfiles = false;
    this.emit({ loading: true });
    return read;
  }
  private consumeRefresh() {
    if (!this.refreshDeferred || !this.visible || this.active || this.external.size || this.queue.size || this.paused || this.reading) return;
    const profiles = this.refreshProfiles;
    this.refreshDeferred = false;
    this.refreshProfiles = false;
    void this.refresh(false, profiles);
  }
  ensureModels(): Promise<void> {
    if (this.modelsRequested) return this.modelsReading ?? Promise.resolve();
    this.modelsRequested = true;
    return this.startModelsRead(false);
  }
  refreshModels(markNew = false): Promise<void> {
    this.modelsRequested = true;
    if (this.modelsReading) return this.modelsReading;
    return this.startModelsRead(markNew);
  }
  private invalidateModels() {
    if (!this.modelsRequested) return;
    if (!this.visible || this.modelsReading) {
      this.modelsDeferred = true;
      return;
    }
    void this.startModelsRead(false);
  }
  private consumeModels() {
    if (!this.modelsDeferred || !this.visible || this.modelsReading) return;
    const markNew = this.modelsDeferredMarkNew;
    this.modelsDeferred = false;
    this.modelsDeferredMarkNew = false;
    void this.startModelsRead(markNew);
  }
  private startModelsRead(markNew: boolean): Promise<void> {
    if (!this.visible) {
      this.modelsDeferred = true;
      this.modelsDeferredMarkNew ||= markNew;
      return Promise.resolve();
    }
    this.modelsDeferred = false;
    this.modelsDeferredMarkNew = false;
    const previous = markNew ? new Set(catalogKeys(this.modelsData ?? this.raw?.models)) : null;
    this.emitModels({ loading: true, error: '' });
    const work = this.api.get<ModelCatalog>('/api/settings/models').then(result => {
      const newKeys = new Set(previous ? catalogKeys(result).filter(key => !previous.has(key)) : []);
      this.modelsData = result;
      this.emitModels({ data: result, loading: false, error: '', newKeys });
    }, error => {
      this.emitModels({ loading: false, error: message(error) });
    }).finally(() => {
      if (this.modelsReading === work) {
        this.modelsReading = undefined;
        this.consumeModels();
      }
    });
    this.modelsReading = work;
    return work;
  }
  private emitModels(patch: Partial<ModelsSnapshot>) {
    this.emit({ models: { ...this.state.models, ...patch } });
  }
  form<T>(id: string): (FormDraft & { value: T }) | undefined {
    return this.forms.get(id) as (FormDraft & { value: T }) | undefined;
  }
  edit<T>(id: string, value: T, clean = false) {
    const prior = this.forms.get(id);
    if (this.saves.get(id)?.phase === 'error') this.clear(id);
    this.forms.set(id, {
      value, base: prior?.base ?? this.raw?.revision ?? '', generation: ++this.nextGeneration,
      ...(clean ? { clean: true } : {}),
    });
    this.emit();
  }
  private discardDraft(id: string) {
    this.queue.delete(id); this.saves.delete(id); this.forms.delete(id);
    if (!this.queue.size) this.clearTimer();
  }
  clearForm(id: string, generation?: number) {
    if (generation !== undefined && this.forms.get(id)?.generation !== generation) return;
    this.forms.delete(id);
    this.emit();
  }
  markCleanForm(id: string, generation?: number) {
    const draft = this.forms.get(id);
    if (!draft || (generation !== undefined && draft.generation !== generation)) return;
    this.forms.set(id, { ...draft, clean: true });
    this.emit();
  }
  attachForm(id: string, generation: number, formId?: string) {
    const entry = this.saves.get(id);
    if (!entry || !isActiveSave(entry)) return;
    if (formId && formId !== id) entry.boundForms = { ...entry.boundForms, [formId]: generation };
    else entry.formGeneration = generation;
  }
  isSending = (id: string) => this.sending.has(id);
  isProjected = (id: string) => this.entryProjected(this.saves.get(id));
  dirty = () => !!(this.active || this.external.size || this.saves.size || [...this.forms.values()].some(draft => !draft.clean));
  cancelPending(id: string) {
    const phase = this.saves.get(id)?.phase;
    if (!phase || phase === 'saving') return;
    this.clear(id);
  }
  clear(id: string) {
    this.queue.delete(id); this.saves.delete(id);
    this.writeSerial++;
    if (!this.queue.size) this.clearTimer();
    this.emit(); this.consumeRefresh();
  }
  schedule(id: string, spec: SaveSpec, error = '', delay = 0) {
    this.scheduleEntry(id, spec, this.forms.get(id)?.generation, error, delay);
  }
  private boundBase(boundForms?: Readonly<Record<string, number>>) {
    for (const [formId, gen] of Object.entries(boundForms ?? {})) {
      const draft = this.forms.get(formId);
      if (draft?.generation === gen && draft.base) return draft.base;
    }
    return undefined;
  }
  private scheduleEntry(id: string, spec: SaveSpec, formGeneration: number | undefined, error: string, delay: number) {
    this.clearTimer();
    const base = this.forms.get(id)?.base ?? this.boundBase(spec.boundForms) ?? this.saves.get(id)?.base ?? this.raw?.revision ?? '';
    const entry: SaveEntry = { ...spec, base, formGeneration, phase: error ? 'invalid' : 'pending', error };
    this.saves.set(id, entry); this.writeSerial++;
    if (error) this.queue.delete(id); else this.queue.add(id);
    this.emit();
    if (this.queue.size && !this.paused) {
      if (delay <= 0) void this.flush();
      else this.timer = setTimeout(() => { this.timer = undefined; void this.flush(); }, delay);
    }
    this.consumeRefresh();
  }
  retry(id: string) {
    const entry = this.saves.get(id);
    if (entry?.phase !== 'error') return;
    this.scheduleEntry(id, entry, entry.formGeneration, '', 0);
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
    if (this.external.size) { await Promise.allSettled([...this.external]); return this.flush(); }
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
  private matchesForm(id: string, entry: SaveEntry) {
    return entry.formGeneration !== undefined && this.forms.get(id)?.generation === entry.formGeneration;
  }
  private unchangedBoundForms(boundForms?: Readonly<Record<string, number>>) {
    return !boundForms || Object.entries(boundForms).every(([formId, gen]) => {
      const draft = this.forms.get(formId);
      return !draft || draft.generation === gen;
    });
  }
  private clearBoundForms(boundForms?: Readonly<Record<string, number>>) {
    if (!boundForms) return;
    for (const [formId, gen] of Object.entries(boundForms)) {
      if (this.forms.get(formId)?.generation === gen) this.forms.delete(formId);
    }
  }
  private async send(id: string, entry: SaveEntry) {
    try {
      if (entry.confirm) {
        const accepted = await entry.confirm();
        if (this.saves.get(id) !== entry) return;
        if (!accepted) { entry.phase = 'invalid'; this.emit(); return; }
      }
      entry.phase = 'saving'; this.sending.add(id); this.emit();
      const body = entry.build && this.raw ? entry.build(this.raw) : entry.payload;
      const payload = { ...body, ...(entry.revision ? { revision: entry.base } : {}) };
      const result = await this.api.post(entry.path, payload);
      this.sending.delete(id);
      this.accept(id, entry, result, body);
    } catch (error) {
      this.sending.delete(id);
      if ((entry.revision || 'before' in entry.payload) && (error as { status?: number }).status === 409) {
        await this.handleConflict(id, entry, message(error));
        return;
      }
      if (this.saves.get(id) !== entry) return;
      entry.phase = 'error'; entry.error = message(error);
      if (entry.revertOnError) {
        if (this.matchesForm(id, entry)) this.forms.delete(id);
        this.clearBoundForms(entry.boundForms);
      }
      this.emit();
    } finally {
      this.sending.delete(id);
    }
  }
  private async handleConflict(id: string, entry: SaveEntry, error: string) {
    if (this.saves.get(id) === entry) { entry.phase = 'conflict'; entry.error = error; }
    this.blockRevisionQueue(error);
    const unchangedForm = (!this.forms.has(id) || this.matchesForm(id, entry)) && this.unchangedBoundForms(entry.boundForms);
    if (this.saves.get(id) === entry && unchangedForm && entry.path !== '/settings/retro') {
      await this.reloadConflict(id);
    }
  }
  private accept(id: string, entry: SaveEntry, result: Record<string, unknown>, body: Record<string, unknown>) {
    this.writeSerial++;
    const before = result.previous_revision, after = result.revision;
    if (typeof before === 'string' && typeof after === 'string') this.linkRevision(before, after, entry);
    if (this.raw) this.raw = entry.apply?.(this.raw, body) ?? this.raw;
    const current = !result.snapshot_revision || result.snapshot_revision === after;
    if (current && this.raw) {
      for (const key of ['judge', 'retrieval', 'roles', 'roles_inherited', 'retro']) {
        if (result[key]) this.raw = { ...this.raw, [key]: result[key] };
      }
    } else this.refreshDeferred = true;
    entry.onAccepted?.(result);
    this.clearBoundForms(entry.boundForms);
    if (this.saves.get(id) === entry) {
      this.saves.delete(id);
      entry.onSuccess?.(result, entry.formGeneration);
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
  reloadConflict(id: string) {
    const entry = this.saves.get(id), draft = this.forms.get(id);
    const bound = Object.keys(entry?.boundForms ?? {}).map(formId => [formId, this.forms.get(formId)] as const);
    return this.readSettings(false, {
      current: () => this.saves.get(id) === entry && this.forms.get(id) === draft
        && bound.every(([formId, before]) => this.forms.get(formId) === before),
      commit: () => {
        this.discardDraft(id);
        for (const [formId, before] of bound) {
          if (before && this.forms.get(formId) === before) this.forms.delete(formId);
        }
        this.emit({ conflict: this.state.conflict + 1 });
      },
    });
  }
}
export function isActiveSave(entry: { phase: string } | undefined): boolean {
  return entry?.phase === 'pending' || entry?.phase === 'saving' || entry?.phase === 'conflict';
}
export function message(error: unknown) { return error instanceof Error ? error.message : String(error); }
