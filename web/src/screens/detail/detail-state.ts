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

type Override<T> = { signature: string; value: T };

function readStoredTab(key: string): DetailTab | undefined {
  const stored = readPreference(storagePrefix + key);
  return stored && validTabs.has(stored) ? stored as DetailTab : undefined;
}

/**
 * Per-target detail tab memory and local overrides for one mounted TaskDetail host.
 * URL entry intents (run/decision/tab/raw) apply when their signature changes, while
 * explicit user clicks update per-target memory without being overwritten by rerenders.
 */
export class DetailStateStore {
  private remembered = new Map<string, DetailTab>();
  private tabOverrides = new Map<string, Override<DetailTab>>();
  private rawOverrides = new Map<string, Override<boolean>>();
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

  tabFor(entry: DetailEntry): DetailTab {
    const override = this.tabOverrides.get(entry.key);
    if (override?.signature === entry.tabSignature) return override.value;
    return resolveInitialTab(entry, this.rememberedTab(entry.key));
  }

  rawFor(entry: DetailEntry): boolean {
    const override = this.rawOverrides.get(entry.key);
    if (override?.signature === entry.rawSignature) return override.value;
    return resolveInitialRaw(entry);
  }

  selectTab(entry: DetailEntry, tab: DetailTab) {
    this.remembered.set(entry.key, tab);
    writePreference(storagePrefix + entry.key, tab);
    this.tabOverrides.set(entry.key, { signature: entry.tabSignature, value: tab });
    this.publish();
  }

  setRaw(entry: DetailEntry, raw: boolean, nextEntry?: DetailEntry) {
    const activeTab = this.tabFor(entry);
    const target = nextEntry ?? entry;
    this.rawOverrides.set(entry.key, { signature: target.rawSignature, value: raw });
    if (nextEntry && nextEntry.tabSignature !== entry.tabSignature) {
      this.tabOverrides.set(entry.key, { signature: nextEntry.tabSignature, value: activeTab });
    }
    this.publish();
  }
}

export function useDetailState(ref: DetailTaskRef | null, address: Address) {
  const [store] = useState(() => new DetailStateStore());
  useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
  const entry = ref ? readDetailEntry(ref, address) : null;
  const tab: DetailTab = entry ? store.tabFor(entry) : 'log';
  const raw = entry ? store.rawFor(entry) : false;
  return {
    tab,
    raw,
    selectTab: (next: DetailTab) => { if (entry) store.selectTab(entry, next); },
    setRaw: (next: boolean, nextEntry?: DetailEntry) => { if (entry) store.setRaw(entry, next, nextEntry); },
  };
}
