import { createContext } from 'react';
import type { ReactNode } from 'react';
import type { Key, Selection, SortDescriptor } from 'react-aria-components';
import type { WidthColumn, WidthConfig } from './widths';

export type TableColumn<T> = WidthColumn & {
  render: (value: T) => ReactNode;
  sortValue?: (value: T) => string | number | null | undefined;
  firstDirection?: 'ascending' | 'descending';
  rowHeader?: boolean;
  kind?: 'id' | 'title' | 'number' | 'meta' | 'actions';
  headerActions?: ReactNode;
};
export type TableRow<T> = { id: Key; value: T; textValue: string; type?: 'row' };
export type TableGroup<T> = {
  type: 'group'; id: Key; label: string; rows: readonly TableRow<T>[];
  count?: number; leading?: ReactNode; actions?: ReactNode;
  /** A full-width notice with no children or folding control. */
  collapsible?: false;
  /** Omit for a full-width group. Supply other cells for an aligned Goal header. */
  cells?: Readonly<Record<string, ReactNode>>;
};
export type TableItem<T> = TableRow<T> | TableGroup<T>;
/** The mounted table reports whether its current input rows have reached Aria's
 * collection and DOM. null releases the table when its effects disconnect. */
export const TablePublicationContext = createContext<((scroll: HTMLElement, ready: boolean | null) => void) | null>(null);

export type RowTextSource = {
  read: (key: Key) => string | undefined;
  subscribe: (listener: (key: Key, textValue: string) => void) => () => void;
};

export type DataTableProps<T> = Omit<WidthConfig, 'columns'> & {
  label: string; columns: readonly TableColumn<T>[]; items: readonly TableItem<T>[];
  selectionMode?: 'none' | 'single' | 'multiple';
  selectionBehavior?: 'toggle' | 'replace';
  collapsedKeys?: ReadonlySet<Key>;
  onCollapsedChange?: (keys: Set<Key>) => void;
  selectedKeys?: Selection; defaultSelectedKeys?: Iterable<Key>;
  onSelectionChange?: (keys: Selection) => void;
  onRowAction?: (key: Key) => void;
  defaultSortDescriptor?: SortDescriptor;
  emptyState?: ReactNode;
  rowText?: RowTextSource;
};
export const isGroup = <T,>(item: TableItem<T>): item is TableGroup<T> => item.type === 'group';
