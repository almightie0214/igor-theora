import { createContext, useContext, useEffect, useState, useSyncExternalStore } from 'react';
import { ConsoleDataContext } from '../../../data';
import type { ConsoleStore } from '../../../data';
import type { ContentsDraft, DraftTabId } from './types';

export type DraftScrollPlace = {
  readonly bodyTop: number;
  readonly sourceTop: number;
  readonly sourceLeft: number;
};

export type DraftViewState = {
  readonly tab: DraftTabId;
  readonly expandedTasks: readonly string[];
  readonly scroll: Readonly<Partial<Record<DraftTabId, DraftScrollPlace>>>;
};

const EMPTY_VIEW: DraftViewState = { tab: 'design', expandedTasks: [], scroll: {} };
const EMPTY_SCROLL: DraftScrollPlace = { bodyTop: 0, sourceTop: 0, sourceLeft: 0 };

export function chatReadingKey(project: string, chatId?: number): string {
  return JSON.stringify([project, chatId ?? null]);
}

export function draftReadingKey(project: string, chatId: number | undefined, draftId: string): string {
  return JSON.stringify([project, chatId ?? null, draftId]);
}

export class DraftReadingMemory {
  private selected = new Map<string, string>();
  private views = new Map<string, DraftViewState>();
  private listeners = new Set<() => void>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  selectedDraft(project: string, chatId?: number): string {
    return this.selected.get(chatReadingKey(project, chatId)) ?? '';
  }

  setSelectedDraft(project: string, chatId: number | undefined, draftId: string) {
    const key = chatReadingKey(project, chatId);
    if ((this.selected.get(key) ?? '') === draftId) return;
    if (draftId) this.selected.set(key, draftId);
    else this.selected.delete(key);
    this.emit();
  }

  view(project: string, chatId: number | undefined, draftId: string): DraftViewState {
    if (!draftId) return EMPTY_VIEW;
    return this.views.get(draftReadingKey(project, chatId, draftId)) ?? EMPTY_VIEW;
  }

  setTab(project: string, chatId: number | undefined, draftId: string, tab: DraftTabId) {
    if (!draftId) return;
    const key = draftReadingKey(project, chatId, draftId);
    const current = this.views.get(key) ?? EMPTY_VIEW;
    if (current.tab === tab) return;
    this.views.set(key, { ...current, tab });
    this.emit();
  }

  setTaskExpanded(project: string, chatId: number | undefined, draftId: string, taskId: string, open: boolean) {
    if (!draftId) return;
    const key = draftReadingKey(project, chatId, draftId);
    const current = this.views.get(key) ?? EMPTY_VIEW;
    if (current.expandedTasks.includes(taskId) === open) return;
    const expandedTasks = open
      ? [...current.expandedTasks, taskId]
      : current.expandedTasks.filter(id => id !== taskId);
    this.views.set(key, { ...current, expandedTasks });
    this.emit();
  }

  scrollPlace(project: string, chatId: number | undefined, draftId: string, tab: DraftTabId): DraftScrollPlace {
    return this.view(project, chatId, draftId).scroll[tab] ?? EMPTY_SCROLL;
  }

  setScrollPlace(project: string, chatId: number | undefined, draftId: string, tab: DraftTabId, place: DraftScrollPlace) {
    if (!draftId) return;
    const key = draftReadingKey(project, chatId, draftId);
    const current = this.views.get(key) ?? EMPTY_VIEW;
    const prev = current.scroll[tab];
    if (prev && prev.bodyTop === place.bodyTop && prev.sourceTop === place.sourceTop && prev.sourceLeft === place.sourceLeft) {
      return;
    }
    this.views.set(key, { ...current, scroll: { ...current.scroll, [tab]: place } });
  }

  private emit() {
    for (const listener of this.listeners) listener();
  }
}

const storeMemories = new WeakMap<ConsoleStore, DraftReadingMemory>();
export const DraftReadingMemoryContext = createContext<DraftReadingMemory | null>(null);

function memoryForStore(store: ConsoleStore): DraftReadingMemory {
  let memory = storeMemories.get(store);
  if (!memory) {
    memory = new DraftReadingMemory();
    storeMemories.set(store, memory);
  }
  return memory;
}

export function useDraftReadingMemory(): DraftReadingMemory {
  const explicit = useContext(DraftReadingMemoryContext);
  const store = useContext(ConsoleDataContext);
  const [fallback] = useState(() => new DraftReadingMemory());
  if (explicit) return explicit;
  if (store) return memoryForStore(store);
  return fallback;
}

export function useDraftSelection(
  project: string,
  chatId: number | undefined,
  drafts: readonly ContentsDraft[],
): [string, (draftId: string) => void] {
  const memory = useDraftReadingMemory();
  const selected = useSyncExternalStore(
    memory.subscribe,
    () => memory.selectedDraft(project, chatId),
    () => memory.selectedDraft(project, chatId),
  );
  useEffect(() => {
    if (selected && drafts.length > 0 && !drafts.some(draft => draft.id === selected)) {
      memory.setSelectedDraft(project, chatId, '');
    }
  }, [memory, project, chatId, selected, drafts]);
  return [selected, (draftId: string) => memory.setSelectedDraft(project, chatId, draftId)];
}
