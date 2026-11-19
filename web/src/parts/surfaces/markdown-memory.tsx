import { createContext, useContext, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import type { Key, ColumnProps, SortDescriptor } from 'react-aria-components';
import type { MarkdownIdentitySnapshot } from './markdown-identity';
export type ColumnSize = NonNullable<ColumnProps['width']>;

export type MarkdownTableState = { sort?: SortDescriptor; widths: Map<Key, ColumnSize> };
export class MarkdownMemory {
  private tables = new Map<string, MarkdownTableState>();
  private listeners = new Set<() => void>();
  readonly scrolls = new Map<string, number>();
  readonly documents = new Map<string, MarkdownIdentitySnapshot>();
  constructor(readonly project: string, private widths = new Map<string, Map<Key, ColumnSize>>()) {}
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  get(key: string): MarkdownTableState {
    let value = this.tables.get(key);
    if (!value) { value = { widths: this.widths.get(key) ?? new Map() }; this.tables.set(key, value); }
    return value;
  }
  set(key: string, value: MarkdownTableState) {
    this.tables.set(key, value); this.widths.set(key, value.widths);
    this.listeners.forEach(fn => fn());
  }
}
const MemoryContext = createContext<MarkdownMemory | null>(null);
/** Mount once at the page boundary. A project change resets order, not user widths.
 * Nothing is written to localStorage; a document reload starts a new memory. */
export function MarkdownProvider({ project, children }: { project: string; children: ReactNode }) {
  const [widths] = useState(() => new Map<string, Map<Key, ColumnSize>>());
  const memory = useMemo(() => new MarkdownMemory(project, widths), [project, widths]);
  return <MemoryContext value={memory}>{children}</MemoryContext>;
}
export function MarkdownMemoryBoundary({ project, children }: { project: string; children: ReactNode }) {
  const parent = useContext(MemoryContext);
  return parent ? children : <MarkdownProvider project={project}>{children}</MarkdownProvider>;
}
export function useMarkdownDocumentMemory() { return useContext(MemoryContext)!.documents; }
export function useMarkdownTable(key: string) {
  const memory = useContext(MemoryContext);
  if (!memory) throw new Error('MarkdownProvider is required');
  const read = () => memory.get(key);
  const value = useSyncExternalStore(memory.subscribe, read, read);
  return { value, memory, set: (next: MarkdownTableState) => memory.set(key, next) };
}
