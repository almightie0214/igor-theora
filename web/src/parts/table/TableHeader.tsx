import { Column, TableHeader } from 'react-aria-components';
import type { SortDescriptor } from 'react-aria-components';
import { Button, Icon } from '../controls';
import type { TableColumn } from './types';
import type { WidthConfig, Widths } from './widths';
import type { Layout } from './useSizing';
import type { TableResize } from './resize';
import { ResizeHandle } from './ResizeHandle';

export function renderHeader<T>(columns: readonly TableColumn<T>[], config: WidthConfig, values: Widths,
  layout: Layout, resize: TableResize, order: SortDescriptor | undefined, sort: (key: string) => void) {
  return <TableHeader columns={columns} dependencies={[values, order, layout, resize]}>
    {column => <Column id={column.id} textValue={column.label} allowsSorting={!!column.sortValue}
      isRowHeader={column.rowHeader || column.id === config.room} width={values[column.id]}
      minWidth={column.minWidth} className="table-column" data-column={column.id}>
      <div className="table-heading">
        {column.sortValue ? <Button className="table-sort" onPress={() => sort(column.id)}>
          <span className="table-column-label">{column.label}</span>
          <span className="table-sort-mark" data-active={order?.column === column.id || undefined}>
            <Icon name="down" className={order?.direction === 'ascending' ? 'table-up' : ''} />
          </span>
        </Button> : <span className="table-column-label">{column.label}</span>}
        {column.headerActions}
      </div>
      {column.id !== columns.at(-1)?.id && <ResizeHandle config={config} column={column.id}
        values={values} layout={layout} resize={resize} />}
    </Column>}
  </TableHeader>;
}
