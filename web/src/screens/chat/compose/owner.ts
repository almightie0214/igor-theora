import { createContext } from 'react';
import { t } from '../../../app/language';
import type { DraftFile } from '../../chat-files';
import type { Turn } from '../types';
import { DraftFileQueue, buildDraftFile } from '../../chat-files';
import type { ComposeStorage, Draft, LocalRequest } from './storage';
import { emptyDraft } from './storage';

export const ComposeOwnerContext = createContext<ComposeOwner | null>(null);
export type ComposeSlot = { key: string };
export type ComposeTarget = string | ComposeSlot;
export type ComposeEntry = { draft: Draft; revision: number; ready: boolean; busy: boolean; composing: boolean; error: string; modelUnsaved?: boolean; stopTarget?: number; accepted?: Turn };
const message = (error: unknown) => error instanceof Error ? error.message : String(error);
const freshEntry = (ready = false): ComposeEntry => ({ draft: emptyDraft(), revision: 0, ready, busy: false, composing: false, error: '' });
const hasDraftState = (entry: ComposeEntry) => !!entry.draft.text || entry.draft.files.length > 0
  || entry.draft.requests.length > 0 || !!entry.draft.edit || !!entry.draft.editRequest || !!entry.modelUnsaved;

export class ComposeOwner {
  readonly files = new DraftFileQueue();
  private entries = new Map<string, ComposeEntry>();
  private slots = new Map<string, ComposeSlot>();
  private listeners = new Set<() => void>();
  private writes: Promise<void> = Promise.resolve();
  private loads = new Map<string, Promise<void>>();
  private jobs = new Set<Promise<void>>();
  private modelWrites = new Map<ComposeSlot, Promise<boolean>>();
  trackModel(key: string, job: Promise<boolean>) {
    const slot = this.slot(key);
    this.modelWrites.set(slot, job);
    this.patch(slot, { modelUnsaved: true });
    const completed = job.then(saved => {
      if (this.modelWrites.get(slot) !== job) return;
      this.modelWrites.delete(slot);
      if (saved) this.patch(slot, { modelUnsaved: false });
    }).finally(() => this.jobs.delete(completed));
    this.jobs.add(completed);
    void completed.catch(() => {});
  }
  constructor(private storage: ComposeStorage) {}
  private keyOf(target: ComposeTarget): string { return typeof target === 'string' ? target : target.key; }
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  slot(key: string): ComposeSlot {
    let current = this.slots.get(key);
    if (!current) { current = { key }; this.slots.set(key, current); }
    return current;
  }
  get = (target: ComposeTarget): ComposeEntry => {
    const key = this.keyOf(target);
    let entry = this.entries.get(key);
    if (!entry) { entry = freshEntry(); this.entries.set(key, entry); }
    return entry;
  };
  patch(target: ComposeTarget, patch: Partial<ComposeEntry>) {
    const key = this.keyOf(target);
    this.entries.set(key, { ...this.get(key), ...patch }); this.listeners.forEach(listener => listener());
  }
  change(target: ComposeTarget, patch: Partial<Draft>): boolean {
    const key = this.keyOf(target), entry = this.get(key);
    if (!entry.ready) return false;
    const changed = patch.text !== undefined && patch.text !== entry.draft.text || patch.files !== undefined && patch.files !== entry.draft.files;
    const generation = entry.draft.generation + Number(changed);
    this.patch(key, { draft: { ...entry.draft, ...patch, generation }, revision: entry.revision + 1 });
    void this.persist(key).catch(error => this.patch(key, { error: message(error) }));
    return true;
  }
  persist(target: ComposeTarget) {
    const key = this.keyOf(target), entry = this.get(key);
    if (!entry.ready) return Promise.reject(new Error(entry.error || t('불러오는 중…')));
    const draft = entry.draft;
    const write = this.writes.then(() => this.storage.save(key, draft));
    this.writes = write.catch(() => {});
    return write;
  }
  load(target: ComposeTarget): Promise<void> {
    const key = this.keyOf(target);
    if (this.get(key).ready) return Promise.resolve();
    const existing = this.loads.get(key); if (existing) return existing;
    const job = this.storage.load(key).then(async value => {
      const draft = value ? await this.hydrate(value) : undefined;
      this.patch(key, draft ? { draft, ready: true, error: '' } : { ready: true, error: '' });
    }).catch(error => { this.loads.delete(key); this.patch(key, { error: message(error) }); });
    this.loads.set(key, job); return job;
  }
  private async hydrate(value: Draft): Promise<Draft> {
    const files = async (items: readonly DraftFile[]) => Promise.all(items.map(async file => ({ ...await buildDraftFile(file.name, file.mime, file.bytes), id: file.id })));
    return { ...value, files: await files(value.files), requests: await Promise.all(value.requests.map(async request => ({
      ...request, files: await files(request.files), state: request.state === 'sending' ? 'uncertain' as const : request.state,
    }))) };
  }
  updateRequest(target: ComposeTarget, request: LocalRequest, patch?: Partial<LocalRequest>) {
    const requests = this.get(target).draft.requests;
    const same = (item: LocalRequest) => item.payload.request_id === request.payload.request_id;
    this.change(target, { requests: patch ? requests.map(item => same(item) ? { ...item, ...patch } : item) : requests.filter(item => !same(item)) });
  }
  async restore(target: ComposeTarget, request: LocalRequest, isCurrent = () => true) {
    await this.files.whenIdle();
    const entry = this.get(target), draft = entry.draft;
    if (!entry.ready || !isCurrent()) return false;
    if (entry.composing || draft.edit || draft.text || draft.files.length) {
      this.patch(target, { error: t('작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 되돌리세요') }); return false;
    }
    this.change(target, { text: request.payload.text, files: request.files, requests: draft.requests.filter(r => r.payload.request_id !== request.payload.request_id) });
    await this.persist(target); return true;
  }
  async adopt(fromTarget: ComposeTarget, next: string, canCarry = () => true) {
    const slot = typeof fromTarget === 'string' ? this.slots.get(fromTarget) : fromTarget;
    const key = this.keyOf(fromTarget);
    if (key === next) return;
    await this.load(key); await this.load(next);
    const from = slot ? slot.key : key;
    if (from === next || !this.get(from).ready) return;
    const original = this.get(from), destination = this.get(next);
    if (!canCarry() || !destination.ready || hasDraftState(destination)) {
      // A completed request does not own a later visit's shared draft, files or model jobs.
      // Leave its slot in place so pending attachment/model callbacks still reach that draft.
      this.patch(next, { accepted: destination.accepted ?? original.accepted });
      this.patch(from, { accepted: undefined });
      if (!destination.ready) throw new Error(destination.error || t('불러오는 중…'));
      return;
    }
    if (slot && this.slots.get(from) === slot) { slot.key = next; this.slots.delete(from); this.slots.set(next, slot); }
    this.loads.delete(from); this.entries.set(from, freshEntry(true));
    this.patch(next, { ...original, ready: true });
    // Queue the destination and cleanup together, before a reused source key can enqueue a new draft.
    const moved = this.get(next).draft;
    const write = this.writes.then(async () => { await this.storage.save(next, moved); await this.storage.save(from, emptyDraft()); });
    this.writes = write.catch(() => {}); await write;
  }
  async settle() {
    await this.files.whenIdle(); await Promise.all(this.jobs); await Promise.all(this.loads.values()); await this.writes;
    const unread = [...this.entries.values()].find(entry => !entry.ready);
    if (unread) throw new Error(unread.error || t('불러오는 중…'));
    await Promise.all([...this.entries.keys()].map(key => this.persist(key)));
  }
  dirty() { return [...this.entries.values()].some(hasDraftState); }
}
