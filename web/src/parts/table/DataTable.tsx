import { useMemo, useState } from 'react';
import type { ComponentPropsWithRef } from 'react';
import { ResizableTableContainer, Table, TableBody } from 'react-aria-components';
import type { Key } from 'react-aria-components';
import { t } from '../../app/language';
import { configurationKey, fitWidths, sumWidths } from './widths';
import { useTablePreferences } from './preferences';
import { useSizing } from './useSizing';
import { useTableResize } from './resize';
import { nextOrder, visibleRows } from './order';
import { renderHeader } from './TableHeader';
import { PublishedTable, renderRow } from './TableBody';
import type { DataTableProps } from './types';
import './table.css';

export function DataTable<T>(props: DataTableProps<T>) {
  // A new column configuration is a new table. Data updates never change this key.
  return <ConfiguredTable key={configurationKey(props)} {...props} />;
}
function ConfiguredTable<T>({ columns, widthKey, room, saved, memory, items, label,
  selectionMode = 'none', selectionBehavior, selectedKeys, defaultSelectedKeys, onSelectionChange, onRowAction,
  defaultSortDescriptor, emptyState, collapsedKeys, onCollapsedChange, rowText }: DataTableProps<T>) {
  const config = useMemo(() => ({ columns, widthKey, room, saved, memory }), [columns, widthKey, room, saved, memory]);
  const { preferences, widths, order } = useTablePreferences(config);
  const [localCollapsed, setCollapsed] = useState<ReadonlySet<Key>>(() => new Set());
  const collapsed = collapsedKeys ?? localCollapsed;
  const rows = useMemo(() => visibleRows(items, columns, order, collapsed), [items, columns, order, collapsed]);
  const { ref, layout } = useSizing(config, rows.length);
  const fitted = useMemo(() => fitWidths(config, layout.area, widths, layout.content, layout.heads), [config, layout, widths]);
  const resize = useTableResize(config, fitted, layout, values => preferences.setWidths(config, values));
  const action = onRowAction && ((key: Key) => {
    if (!items.some(item => item.type === 'group' && item.id === key)) onRowAction(key);
  });
  const sort = (key: string) => {
    const column = columns.find(column => column.id === key);
    if (column?.sortValue) preferences.setOrder(config, nextOrder(order, column));
  };
  const toggle = (id: string | number) => {
    const next = new Set(collapsed);
    if (next.has(id)) next.delete(id); else next.add(id);
    if (collapsedKeys === undefined) setCollapsed(next);
    onCollapsedChange?.(next);
  };
  return <div ref={ref} className="table-scroll" tabIndex={0} role="region"
    aria-label={t('{0} 표 가로 스크롤', label)}
    onPointerDownCapture={resize.clearClick}
    onClickCapture={event => {
      if (resize.consumeClick()) {
        event.preventDefault(); event.stopPropagation();
      }
    }}>
    <ResizableTableContainer className="table-container" onResize={resize.change} onResizeEnd={resize.commit}>
      <Table aria-label={label} className="data-table" style={{ width: sumWidths(resize.values) }}
        render={(dom, { state }) => <PublishedTable {...dom as ComponentPropsWithRef<'table'>} collection={state.collection} rows={rows} columnCount={columns.length} rowText={rowText} />}
        selectionMode={selectionMode} selectionBehavior={selectionBehavior} selectedKeys={selectedKeys} defaultSelectedKeys={defaultSelectedKeys}
        onSelectionChange={onSelectionChange} onRowAction={action}
        sortDescriptor={order ?? defaultSortDescriptor} onSortChange={descriptor => sort(String(descriptor.column))}>
        {renderHeader(columns, config, resize.values, layout, resize, order ?? defaultSortDescriptor, sort)}
        <TableBody items={rows} dependencies={[columns, collapsed]} renderEmptyState={() => emptyState}>
          {item => renderRow(item, columns, collapsed, toggle)}
        </TableBody>
      </Table>
    </ResizableTableContainer>
  </div>;
}
