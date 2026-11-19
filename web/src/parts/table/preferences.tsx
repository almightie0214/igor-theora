import { createContext, useContext, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import type { SortDescriptor } from 'react-aria-components';
import { configurationKey, readWidthRecord, readWidths, storageKey } from './widths';
import type { WidthConfig, Widths, WidthStorage } from './widths';

type Preferences = { config: WidthConfig; widths: Widths; order?: SortDescriptor };

// The shell owns one instance per page. Reset orders on project selection, not on SSE updates.
export class TablePreferences {
  private values = new Map<string, Preferences>();
  private listeners = new Set<() => void>();
  constructor(private storage?: WidthStorage) {}
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  get(config: WidthConfig): Preferences {
    const key = configurationKey(config);
    let value = this.values.get(key);
    if (!value) {
      value = { config, widths: config.memory === 'page' ? {} : readWidths(config, this.storage) };
      this.values.set(key, value);
    }
    return value;
  }
  setOrder(config: WidthConfig, order?: SortDescriptor) {
    this.values.set(configurationKey(config), { ...this.get(config), order });
    this.emit();
  }
  resetOrders() {
    for (const [key, value] of this.values) this.values.set(key, { ...value, order: undefined });
    this.emit();
  }
  setWidths(config: WidthConfig, widths: Widths) {
    const saved = Object.fromEntries(Object.entries(widths).filter(([key]) => config.saved.includes(key)));
    if (config.memory !== 'page') {
      try {
        const existing = readWidthRecord(config, this.storage);
        (this.storage ?? globalThis.localStorage).setItem(storageKey(config), JSON.stringify({ ...existing, ...saved }));
      }
      catch { /* Keep the current page's values even when browser storage is unavailable. */ }
    }
    // Configurations sharing a storage key share persisted columns, not their fitted room widths.
    for (const [key, value] of this.values) {
      if (config.memory === 'page' || value.config.memory === 'page' || value.config.widthKey !== config.widthKey) continue;
      const valid = Object.fromEntries(value.config.columns.filter(column => saved[column.id] >= column.minWidth)
        .map(column => [column.id, saved[column.id]]));
      this.values.set(key, { ...value, widths: { ...value.widths, ...valid } });
    }
    this.values.set(configurationKey(config), { ...this.get(config), widths });
    this.emit();
  }
  private emit() { for (const listener of this.listeners) listener(); }
}

const PreferencesContext = createContext<TablePreferences | null>(null);
export function TablePreferencesProvider({ children, preferences }: {
  children: ReactNode; preferences: TablePreferences;
}) {
  return <PreferencesContext value={preferences}>{children}</PreferencesContext>;
}

export function useTablePreferences(config: WidthConfig) {
  const supplied = useContext(PreferencesContext);
  const [local] = useState(() => new TablePreferences());
  const preferences = supplied ?? local;
  const value = useSyncExternalStore(preferences.subscribe, () => preferences.get(config));
  return { preferences, ...value };
}
