import { Cell, Row } from 'react-aria-components';
import type { TableRenderProps } from 'react-aria-components';
import { mergeRefs } from 'react-aria';
import { useContext, useLayoutEffect, useRef } from 'react';
import type { ComponentPropsWithRef, KeyboardEvent } from 'react';
import { Button, Icon } from '../controls';
import { isGroup, TablePublicationContext } from './types';
import type { TableColumn, TableItem, TableGroup } from './types';

/** This is Aria's rendered table, not the parent that supplies its collection.
 * Descendant refs are attached before this effect, including on Activity reveal. */
export function PublishedTable<T>({ collection, rows, columnCount, ...dom }: ComponentPropsWithRef<'table'> & {
  collection: TableRenderProps['state']['collection']; rows: readonly TableItem<T>[]; columnCount: number;
}) {
  const ref = useRef<HTMLTableElement>(null), publish = useContext(TablePublicationContext);
  useLayoutEffect(() => {
    const table = ref.current, scroll = table?.closest<HTMLElement>('.table-scroll');
    if (!table || !scroll || !publish) return;
    const current = collection.rows;
    const ready = collection.columns.length === columnCount
      && [...collection].some(node => node.type === 'tablebody')
      && current.length === rows.length && current.every((node, index) => node.value === rows[index])
      && table.querySelectorAll('tbody tr[data-key]').length === rows.length;
    publish(scroll, ready);
    return () => publish(scroll, null);
  }, [collection, rows, columnCount, publish]);
  return <table {...dom} ref={mergeRefs(dom.ref, ref)} />;
}

function groupTitle<T>(item: TableGroup<T>, collapsed: ReadonlySet<string | number>, toggle: (id: string | number) => void) {
  if (item.collapsible === false) return <div className="table-group-content">{item.leading}{item.label}{item.actions}</div>;
  return <div className="table-group-content">
    <Button className="table-group-toggle" aria-expanded={!collapsed.has(item.id)}
      onPress={() => toggle(item.id)}>
      <Icon name="down" className={collapsed.has(item.id) ? 'table-closed' : ''} />
      {item.leading}<span className="table-group-label">{item.label}</span>
      {item.count !== undefined && <span className="table-meta">{item.count}</span>}
    </Button>
    {item.actions && <div className="table-group-actions">{item.actions}</div>}
  </div>;
}

function editorKeys(event: KeyboardEvent<HTMLDivElement>) {
  if (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable="true"]')) {
    event.stopPropagation();
  }
}

export function renderRow<T>(item: TableItem<T>, columns: readonly TableColumn<T>[],
  collapsed: ReadonlySet<string | number>, toggle: (id: string | number) => void) {
  if (isGroup(item)) {
    const title = groupTitle(item, collapsed, toggle);
    return <Row id={item.id} textValue={item.label} className="table-group" isDisabled disabledBehavior="selection">
      {item.cells ? columns.map((column, index) => <Cell key={column.id}>
        {index === 0 ? title : item.cells?.[column.id]}
      </Cell>) : <Cell colSpan={columns.length}>{title}</Cell>}
    </Row>;
  }
  return <Row id={item.id} textValue={item.textValue} className="table-row">
    {columns.map(column => <Cell key={column.id} data-column={column.id} data-kind={column.kind}>
      <div className={`table-cell-content ${column.kind === 'actions' ? 'table-row-actions' : ''}`} onKeyDown={editorKeys} onKeyUp={editorKeys}>
        {column.render(item.value)}
      </div>
    </Cell>)}
  </Row>;
}
