import { useLayoutEffect, useMemo, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { ApiClient } from '../../data/api';
import { useApi } from '../../data/context';
import { ApiError } from '../../data/errors';
import { chooseEffort, chooseModel, initialModel, toggleFast } from './model-calc';
import type { ModelChoice, ModelSettings } from './types';

export type ChatModelInput = {
  chat: number;
  source: string;
  settings: ModelSettings | null;
  /** For an async start read, capture selectionVersion after waitForWrites and
   * before reading. Deliver the settled settings with the chat: 0 transition;
   * failed means settings is the last available snapshot. Omit for a synchronous snapshot.
   * Project-only moves and ordinary SSE/settings refreshes are not new starts. */
  startRead?: { selectionVersion: number; failed?: boolean };
  /** undefined means the existing room has not been read yet. */
  room?: { readonly model?: ModelChoice | null } | null;
  editing?: boolean;
};
type ModelState = {
  model: ModelChoice | null;
  /** Include the current model in the next send/edit when dirty (always for a new room). */
  dirty: boolean;
  saving: number;
  error: ApiError | null;
  note: string;
  selectionVersion: number;
};

// This owner consumes room/settings projections; it does not open an SSE connection.
class ChatModelState {
  private state: ModelState = { model: null, dirty: false, saving: 0, error: null, note: '', selectionVersion: 0 };
  private listeners = new Set<() => void>();
  private generation = 0;
  private change = 0;
  private active = false;
  private writes: Promise<void> = Promise.resolve();
  private knownStart: ModelChoice | null | undefined;
  private unsavedStart = false;
  private roomValue = '';
  private input: ChatModelInput = { chat: 0, source: '', settings: null };
  private initialized = false;
  constructor(private api: ApiClient) {}
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  start = () => { this.active = true; return () => { this.active = false; this.generation++; }; };
  private publish(patch: Partial<ModelState>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach(listener => listener());
  }
  private initialize() {
    const { chat, settings, room } = this.input;
    this.roomValue = JSON.stringify(room?.model ?? null);
    if (!settings || (chat && room === undefined)) return;
    const model = chat ? initialModel(settings, room || {}) : this.newRoomModel(settings);
    if (model) this.publish({ model, dirty: !chat });
  }
  private newRoomModel(settings: ModelSettings) {
    const read = this.input.startRead;
    const local = this.unsavedStart || read?.failed || (read && read.selectionVersion < this.change);
    const model = initialModel(settings, null, local ? this.knownStart ?? settings.design_model : settings.design_model);
    // A failed pick supplies one start, not a permanent replacement for server settings.
    this.unsavedStart = false;
    this.knownStart = model;
    return model;
  }
  update = (input: ChatModelInput) => {
    const previous = this.input;
    this.input = input;
    if (!this.initialized) { this.initialized = true; this.initialize(); return; }
    if (previous.chat !== input.chat || previous.source !== input.source) {
      this.generation++;
      // The new-room draft is project-independent, but save responses are not.
      if (!previous.chat && !input.chat) {
        this.publish({ saving: 0, error: null });
        if (!this.state.model) this.initialize();
        return;
      }
      this.publish({ model: null, dirty: false, saving: 0, error: null, note: '' });
      this.initialize();
      return;
    }
    if (!this.state.model) { this.initialize(); return; }
    this.syncRoom();
  };
  private syncRoom() {
    const { chat, settings, room, editing } = this.input;
    const roomValue = JSON.stringify(room?.model ?? null);
    const changed = roomValue !== this.roomValue;
    if (this.state.dirty || this.state.saving) { this.roomValue = roomValue; return; }
    if (editing) return;
    this.roomValue = roomValue;
    if (chat && changed && settings && room !== undefined) {
      this.publish({ model: initialModel(settings, room || {}), dirty: false, note: '' });
    }
  }
  selectModel = (target: Pick<ModelChoice, 'provider' | 'model'>) => {
    if (!this.input.settings) return;
    const result = chooseModel(target, this.state.model, this.input.settings);
    this.save(result.model, result.note);
  };
  selectEffort = (index: number) => {
    if (!this.input.settings) return;
    const next = chooseEffort(this.state.model, this.input.settings.models, index);
    if (next && next !== this.state.model) this.save(next);
  };
  toggleFast = () => {
    if (!this.input.settings) return;
    const next = toggleFast(this.state.model, this.input.settings.models);
    if (next && next !== this.state.model) this.save(next);
  };
  private save(model: ModelChoice, note = '') {
    const { chat, source } = this.input, generation = this.generation, change = ++this.change;
    const current = () => this.active && this.generation === generation && this.change === change;
    this.knownStart = { ...model };
    this.unsavedStart = false;
    this.publish({ model, note, dirty: true, error: null, saving: this.state.saving + 1, selectionVersion: change });
    this.writes = this.writes.then(async () => {
      try {
        const result = await this.api.post<{ model: ModelChoice; error?: string }>('/design/model', { chat, model }, { project: source });
        if (result.status !== 200) throw new ApiError(result.error || t('모델 선택을 저장하지 못했습니다.'), 'http', this.api.errors.begin(), result.status);
        if (current()) {
          this.knownStart = { ...result.model };
          this.publish({ model: result.model, dirty: !chat, error: null });
        }
      } catch (failure) {
        if (current()) {
          const error = failure instanceof ApiError ? failure : new ApiError(String(failure), 'network', this.api.errors.begin());
          this.unsavedStart = true;
          this.publish({ error });
          this.api.errors.report(error);
        }
      } finally {
        if (this.active && this.generation === generation) this.publish({ saving: this.state.saving - 1 });
      }
    });
  }
  /** Wait through selections queued while waiting. False means failure or navigation;
   * dirty is separate: a successfully saved new-room pick still belongs in the send. */
  waitForWrites = async (): Promise<boolean> => {
    const generation = this.generation;
    let writes: Promise<void>;
    do { writes = this.writes; await writes; } while (writes !== this.writes);
    return this.active && this.generation === generation && !this.state.error;
  };
}

export function useChatModelState(input: ChatModelInput) {
  const api = useApi();
  const owner = useMemo(() => new ChatModelState(api), [api]);
  useLayoutEffect(() => owner.start(), [owner]);
  useLayoutEffect(() => owner.update(input), [owner, input]);
  const state = useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  return { ...state, selectModel: owner.selectModel, selectEffort: owner.selectEffort, toggleFast: owner.toggleFast, waitForWrites: owner.waitForWrites };
}
