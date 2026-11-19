import { createContext, useContext, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import type { Key, ColumnProps, SortDescriptor } from 'react-aria-components';
import type { MarkdownIdentitySnapshot } from './markdown-identity';
export type ColumnSize = NonNullable<ColumnProps['width']>;

export type MarkdownTableState = { sort?: SortDescriptor; widths: Map<Key, ColumnSize> };
export class MarkdownMemory {
  private tables = new Map<string, MarkdownTableState>();
  private listeners = new Set<() => void>();
  constructor(readonly project: string, private widths: Map<string, Map<Key, ColumnSize>>,
    readonly scrolls: Map<string, number>, readonly identities: Map<string, MarkdownIdentitySnapshot>) {}
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  get(key: string, widthKey: string): MarkdownTableState {
    let value = this.tables.get(key);
    if (!value) { value = { widths: this.widths.get(widthKey) ?? new Map() }; this.tables.set(key, value); }
    return value;
  }
  set(key: string, widthKey: string, value: MarkdownTableState) {
    this.tables.set(key, value); this.widths.set(widthKey, value.widths);
    this.listeners.forEach(fn => fn());
  }
}
const MemoryContext = createContext<MarkdownMemory | null>(null);
/** Mount once at the page boundary. Project changes reset sorting; target scroll,
 * width preferences and the identities interpreting them share the page lifetime.
 * Nothing is written to localStorage; a document reload starts a new memory. */
export function MarkdownProvider({ project, children }: { project: string; children: ReactNode }) {
  const [widths] = useState(() => new Map<string, Map<Key, ColumnSize>>());
  const [scrolls] = useState(() => new Map<string, number>());
  const [identities] = useState(() => new Map<string, MarkdownIdentitySnapshot>());
  const memory = useMemo(() => new MarkdownMemory(project, widths, scrolls, identities), [project, widths, scrolls, identities]);
  return <MemoryContext value={memory}>{children}</MemoryContext>;
}
export function MarkdownMemoryBoundary({ project, children }: { project: string; children: ReactNode }) {
  const parent = useContext(MemoryContext);
  return parent ? children : <MarkdownProvider project={project}>{children}</MarkdownProvider>;
}
export function useMarkdownIdentityMemory() { return useContext(MemoryContext)!.identities; }
export function useMarkdownTable(key: string, widthKey: string) {
  const memory = useContext(MemoryContext);
  if (!memory) throw new Error('MarkdownProvider is required');
  const read = () => memory.get(key, widthKey);
  const value = useSyncExternalStore(memory.subscribe, read, read);
  return { value, memory, set: (next: MarkdownTableState) => memory.set(key, widthKey, next) };
}
