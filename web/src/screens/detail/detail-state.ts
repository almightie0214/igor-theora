import { useState, useSyncExternalStore } from 'react';
import type { Address } from '../../app/address';
import { readPreference, writePreference } from '../../shell/environment';
import { readDecisionQuery, readRawQuery, readTabQuery } from './navigation';
import type { DetailTaskRef } from './tabs';
import type { DetailTab } from './types';

export const detailTabOrder: readonly DetailTab[] = ['log', 'task', 'decision', 'goal'];
const validTabs = new Set<string>(detailTabOrder);
const storagePrefix = 'detailTab:';

export function detailTargetKey(ref: DetailTaskRef): string {
  return JSON.stringify([ref.project, ref.goal, ref.task]);
}

export type DetailEntry = {
  key: string;
  run: string;
  decision: string;
  urlTab?: DetailTab;
  urlRaw: boolean;
  tabSignature: string;
  rawSignature: string;
};

export function readDetailEntry(ref: DetailTaskRef, address: Address): DetailEntry {
  const key = detailTargetKey(ref);
  const run = address.run;
  const decision = readDecisionQuery(address.query);
  const urlTab = readTabQuery(address.query);
  const urlRaw = readRawQuery(address.query);
  return {
    key, run, decision, urlTab, urlRaw,
    tabSignature: JSON.stringify([key, run, decision, urlTab ?? '']),
    rawSignature: JSON.stringify([key, run, urlRaw]),
  };
}

/** Entry priority: run > decision > explicit tab query > per-target remembered tab > default log. */
export function resolveInitialTab(entry: DetailEntry, remembered?: DetailTab): DetailTab {
  if (entry.run) return 'log';
  if (entry.decision) return 'decision';
  if (entry.urlTab) return entry.urlTab;
  return remembered ?? 'log';
}

export function resolveInitialRaw(entry: DetailEntry): boolean {
  return entry.run ? false : entry.urlRaw;
}

function readStoredTab(key: string): DetailTab | undefined {
  const stored = readPreference(storagePrefix + key);
  return stored && validTabs.has(stored) ? stored as DetailTab : undefined;
}

/**
 * Persistent per-target tab memory for one TaskDetail host.
 * Current-visit selection overrides live separately in VisitState so navigating
 * through another address or target always re-applies run/decision/tab priority on revisit.
 */
export class DetailStateStore {
  private remembered = new Map<string, DetailTab>();
  private listeners = new Set<() => void>();
  private revision = 0;

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  getSnapshot = () => this.revision;
  private publish() { this.revision++; this.listeners.forEach(listener => listener()); }

  rememberedTab(key: string): DetailTab | undefined {
    const cached = this.remembered.get(key);
    if (cached) return cached;
    const stored = readStoredTab(key);
    if (stored) this.remembered.set(key, stored);
    return stored;
  }

  rememberTab(key: string, tab: DetailTab) {
    this.remembered.set(key, tab);
    writePreference(storagePrefix + key, tab);
    this.publish();
  }
}

type VisitSnapshot = {
  tabSignature: string;
  rawSignature: string;
  tab: DetailTab;
  raw: boolean;
};

type VisitState = {
  current: VisitSnapshot | null;
  pending: VisitSnapshot | null;
};

function nextVisit(state: VisitState, entry: DetailEntry | null, store: DetailStateStore): VisitState {
  if (!entry) return state.current || state.pending ? { current: null, pending: null } : state;
  const { current, pending } = state;
  if (pending && pending.tabSignature === entry.tabSignature && pending.rawSignature === entry.rawSignature) {
    return { current: pending, pending: null };
  }
  if (current && current.tabSignature === entry.tabSignature && current.rawSignature === entry.rawSignature) {
    return state;
  }
  const tabChanged = !current || current.tabSignature !== entry.tabSignature;
  const rawChanged = !current || current.rawSignature !== entry.rawSignature;
  return {
    current: {
      tabSignature: entry.tabSignature,
      rawSignature: entry.rawSignature,
      tab: tabChanged ? resolveInitialTab(entry, store.rememberedTab(entry.key)) : current.tab,
      raw: rawChanged ? resolveInitialRaw(entry) : current.raw,
    },
    pending: null,
  };
}

export function useDetailState(ref: DetailTaskRef | null, address: Address) {
  const [store] = useState(() => new DetailStateStore());
  useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
  const entry = ref ? readDetailEntry(ref, address) : null;
  const [visit, setVisit] = useState<VisitState>(() => nextVisit({ current: null, pending: null }, entry, store));
  const resolved = nextVisit(visit, entry, store);
  if (resolved !== visit) setVisit(resolved);

  const tab: DetailTab = resolved.current?.tab ?? 'log';
  const raw = resolved.current?.raw ?? false;

  const selectTab = (next: DetailTab) => {
    if (!entry) return;
    store.rememberTab(entry.key, next);
    setVisit({
      current: { tabSignature: entry.tabSignature, rawSignature: entry.rawSignature, tab: next, raw },
      pending: null,
    });
  };

  const setRaw = (next: boolean, nextEntry?: DetailEntry) => {
    if (!entry) return;
    const sameAddress = !nextEntry
      || (nextEntry.tabSignature === entry.tabSignature && nextEntry.rawSignature === entry.rawSignature);
    setVisit({
      current: { tabSignature: entry.tabSignature, rawSignature: entry.rawSignature, tab, raw: next },
      pending: sameAddress ? null : {
        tabSignature: nextEntry.tabSignature,
        rawSignature: nextEntry.rawSignature,
        tab,
        raw: next,
      },
    });
  };

  return { tab, raw, selectTab, setRaw };
}
