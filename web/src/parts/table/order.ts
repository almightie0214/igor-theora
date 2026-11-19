import type { SortDescriptor } from 'react-aria-components';
import { langCode } from '../../app/language';
import type { TableColumn, TableRow, TableItem } from './types';
import { isGroup } from './types';

export function nextOrder<T>(order: SortDescriptor | undefined, column: TableColumn<T>): SortDescriptor | undefined {
  const first = column.firstDirection ?? 'ascending';
  if (order?.column !== column.id) return { column: column.id, direction: first };
  return order.direction === first
    ? { column: column.id, direction: first === 'ascending' ? 'descending' : 'ascending' } : undefined;
}
export function compareValues(left: unknown, right: unknown) {
  const a = String(left ?? '').trim(), b = String(right ?? '').trim();
  const x = Number(a), y = Number(b);
  if (a !== '' && b !== '' && Number.isFinite(x) && Number.isFinite(y)) return x - y;
  return a.localeCompare(b, langCode, { numeric: true });
}
function sortRows<T>(rows: readonly TableRow<T>[], column?: TableColumn<T>, order?: SortDescriptor) {
  if (!order || !column?.sortValue) return rows;
  const value = column.sortValue;
  return [...rows].sort((a, b) => compareValues(value(a.value), value(b.value)) * (order.direction === 'descending' ? -1 : 1));
}
export function visibleRows<T>(items: readonly TableItem<T>[], columns: readonly TableColumn<T>[],
  order: SortDescriptor | undefined, collapsed: ReadonlySet<string | number>): TableItem<T>[] {
  const column = columns.find(column => column.id === order?.column);
  const result: TableItem<T>[] = [];
  let run: TableRow<T>[] = [];
  const flush = () => { result.push(...sortRows(run, column, order)); run = []; };
  for (const item of items) {
    if (!isGroup(item)) { run.push(item); continue; }
    flush();
    result.push(item);
    if (!collapsed.has(item.id)) result.push(...sortRows(item.rows, column, order));
  }
  flush();
  return result;
}
