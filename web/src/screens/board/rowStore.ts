import { createContext, useContext, useSyncExternalStore } from 'react';
import type { Key } from 'react-aria-components';
import type { RowTextSource, TableGroup, TableRow } from '../../parts/table';
import type { BoardRow } from './TaskCells';

export type RowSlot = {
  readonly key: string;
  readonly sortProject: string;
  readonly sortGoal: string;
  readonly sortSeq: number;
  readonly initial: BoardRow;
};

export type StructuralGroup = TableGroup<RowSlot> & { readonly structuralKey: string };
export type StructuralItem = TableRow<RowSlot> | StructuralGroup;

export class BoardRowStore {
  private rows = new Map<string, BoardRow>();
  private texts = new Map<string, string>();
  private listeners = new Map<string, Set<() => void>>();
  private textListeners = new Set<(key: Key, textValue: string) => void>();

  readonly rowText: RowTextSource = {
    read: key => this.texts.get(String(key)),
    subscribe: listener => {
      this.textListeners.add(listener);
      return () => { this.textListeners.delete(listener); };
    },
  };

  read(slot: RowSlot): BoardRow {
    return this.rows.get(slot.key) ?? slot.initial;
  }

  subscribe(key: string, listener: () => void) {
    let set = this.listeners.get(key);
    if (!set) {
      set = new Set();
      this.listeners.set(key, set);
    }
    set.add(listener);
    return () => {
      set.delete(listener);
      if (!set.size) this.listeners.delete(key);
    };
  }

  publish(tasks: readonly BoardRow[], keyOf: (task: BoardRow) => string, textOf: (task: BoardRow) => string) {
    const next = new Map<string, BoardRow>();
    const nextTexts = new Map<string, string>();
    const changed: string[] = [];
    const changedTexts: [string, string][] = [];
    for (const task of tasks) {
      const key = keyOf(task);
      next.set(key, task);
      const text = textOf(task);
      nextTexts.set(key, text);
      if (this.texts.get(key) !== text) changedTexts.push([key, text]);
      const prev = this.rows.get(key);
      if (prev !== undefined && prev !== task) changed.push(key);
    }
    this.rows = next;
    this.texts = nextTexts;
    for (const key of changed) {
      const set = this.listeners.get(key);
      if (set) for (const listener of set) listener();
    }
    for (const [key, text] of changedTexts) {
      for (const listener of this.textListeners) listener(key, text);
    }
  }
}

export const BoardRowStoreContext = createContext<BoardRowStore | null>(null);

export function useBoardRow(slot: RowSlot): BoardRow {
  const store = useContext(BoardRowStoreContext);
  return useSyncExternalStore(
    listener => store ? store.subscribe(slot.key, listener) : () => {},
    () => store ? store.read(slot) : slot.initial,
    () => slot.initial,
  );
}

function sameRow(a: TableRow<RowSlot>, b: TableRow<RowSlot>) {
  return a.id === b.id
    && a.value.sortProject === b.value.sortProject
    && a.value.sortGoal === b.value.sortGoal
    && a.value.sortSeq === b.value.sortSeq;
}

function sameGroup(a: StructuralGroup, b: StructuralGroup) {
  if (a.id !== b.id || a.structuralKey !== b.structuralKey || a.rows.length !== b.rows.length) return false;
  return a.rows.every((row, index) => sameRow(row, b.rows[index]));
}

export function sameStructuralItems(prev: readonly StructuralItem[], next: readonly StructuralItem[]) {
  if (prev.length !== next.length) return false;
  for (let i = 0; i < prev.length; i++) {
    const a = prev[i], b = next[i];
    if (a.type === 'group' && b.type === 'group') {
      if (!sameGroup(a, b)) return false;
    } else if (a.type !== 'group' && b.type !== 'group') {
      if (!sameRow(a, b)) return false;
    } else return false;
  }
  return true;
}

