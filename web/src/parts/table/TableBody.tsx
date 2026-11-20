import { Cell, Row } from 'react-aria-components';
import type { KeyboardEvent } from 'react';
import { Button, Icon } from '../controls';
import { isGroup } from './types';
import type { TableColumn, TableItem, TableGroup } from './types';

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
