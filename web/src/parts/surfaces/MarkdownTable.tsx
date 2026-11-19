import { Children, isValidElement, useLayoutEffect, useRef } from 'react';
import type { ComponentPropsWithRef, ReactNode } from 'react';
import { Table, TableHeader, TableBody, Column, Row, Cell, ColumnResizer, ResizableTableContainer } from 'react-aria-components';
import type { Key, SortDescriptor } from 'react-aria-components';
import type { ColumnSize } from './markdown-memory';
import { Button, Icon, IconButton } from '../controls';
import { langCode, t } from '../../app/language';
import { markdownInline } from './markdown-inline';
import type { MarkdownContext } from './markdown-place';
import { useMarkdownTable } from './markdown-memory';
import { MarkdownContinuity } from './MarkdownContinuity';
import { useMarkdownIdentities } from './markdown-identity';
import { markdownIdentityOf, StableMarkdownContent } from './markdown-nodes';

function summary(nodes: ReactNode): { text: string; link: boolean } {
  let text = '', link = false;
  Children.forEach(nodes, node => {
    if (isValidElement<{ children?: ReactNode }>(node)) {
      const child = summary(node.props.children); text += child.text; link ||= node.type === 'a' || child.link;
    } else if (typeof node === 'string' || typeof node === 'number') text += String(node);
  });
  return { text, link };
}
function compare(a: string, b: string) {
  a = a.trim(); b = b.trim();
  const x = Number(a), y = Number(b);
  if (a && b && Number.isFinite(x) && Number.isFinite(y)) return x - y;
  return a.localeCompare(b, langCode, { numeric: true });
}
function nextSort(sort: SortDescriptor | undefined, column: Key): SortDescriptor | undefined {
  if (sort?.column !== column) return { column, direction: 'ascending' };
  return sort.direction === 'ascending' ? { column, direction: 'descending' } : undefined;
}
function HeaderLabel({ nodes, text, link, sort, direction }: {
  nodes: ReactNode; text: string; link: boolean; sort: () => void; direction?: SortDescriptor['direction'];
}) {
  const label = <StableMarkdownContent nodes={nodes} scope="header" />;
  return link ? <><span>{label}</span><IconButton className="surface-markdown-linked-sort" label={text} icon="down" onPress={sort} /></>
    : <Button onPress={sort}>{label}{direction && <Icon className="surface-markdown-sort-icon" name="down" />}</Button>;
}
/** Markdown-only composition until the shared table package is available. */
export function MarkdownTable({ head, rows, context, identityKey }: {
  head: string[]; rows: string[][]; context: MarkdownContext; identityKey: string;
}) {
  const key = JSON.stringify(head), { value, set, memory } = useMarkdownTable(key);
  const box = useRef<HTMLDivElement>(null), transaction = useRef<{ widths: Map<Key, ColumnSize>; cancelled: boolean } | null>(null);
  const scrollKey = JSON.stringify([context.project, context.scope, identityKey]);
  useLayoutEffect(() => { if (box.current) box.current.scrollLeft = memory.scrolls.get(scrollKey) ?? 0; }, [memory, scrollKey]);
  const headers = head.map(raw => { const nodes = markdownInline(raw, context); return { nodes, ...summary(nodes) }; });
  const columnKeys = useMarkdownIdentities(headers.map(column => markdownIdentityOf(column.nodes)), identityKey);
  const columns = headers.map((column, index) => ({ ...column, id: 'column-' + columnKeys[index].id }));
  const content = rows.map(row => head.map((_, column) => markdownInline(row[column] ?? '', context)));
  const rowKeys = useMarkdownIdentities(content.map(markdownIdentityOf), identityKey);
  const body = content.map((cells, order) => ({ id: 'row-' + rowKeys[order].id, order, cells, text: cells.map(cell => summary(cell).text) }));
  const { sort, widths } = value, sortColumn = columns.findIndex(column => column.id === sort?.column);
  if (sort && sortColumn >= 0) body.sort((a, b) => compare(a.text[sortColumn], b.text[sortColumn])
    * (sort.direction === 'ascending' ? 1 : -1) || a.order - b.order);
  const resize = (next: Map<Key, ColumnSize>, end = false) => {
    const active = transaction.current;
    if (!active) return;
    set({ ...value, widths: active.cancelled ? active.widths : new Map(next) });
    if (end) transaction.current = null;
  };
  const cancel = () => {
    if (!transaction.current) return;
    transaction.current.cancelled = true; set({ ...value, widths: transaction.current.widths });
  };
  return <MarkdownContinuity key={memory.project}><ResizableTableContainer ref={box} className="surface-markdown-table"
    render={props => <div {...props} role="region" aria-label={t('{0} 표 가로 스크롤', 'Markdown')} tabIndex={0}
      onKeyDownCapture={event => { if (event.key === 'Escape') cancel(); }} onPointerCancelCapture={cancel} />}
    onScroll={event => { memory.scrolls.set(scrollKey, event.currentTarget.scrollLeft); }}
    onResizeStart={initial => { transaction.current = { widths: new Map(initial), cancelled: false }; }}
    onResize={next => resize(next)} onResizeEnd={next => resize(next, true)}>
    <Table aria-label="Markdown" sortDescriptor={sort} selectionMode="none" keyboardNavigationBehavior="tab">
      <TableHeader>{columns.map(column => <Column key={column.id} id={column.id} isRowHeader={column === columns[0]}
        width={widths.get(column.id)} defaultWidth={column === columns.at(-1) ? '1fr' : 180} minWidth={64}
        textValue={column.text} render={props => <th {...props as ComponentPropsWithRef<'th'>} aria-sort={sort?.column === column.id ? sort.direction : 'none'} />}>
        {({ startResize }) => <div className="surface-markdown-head">
          <HeaderLabel {...column} direction={sort?.column === column.id ? sort.direction : undefined}
            sort={() => set({ ...value, sort: nextSort(sort, column.id) })} />
          {column !== columns.at(-1) && <>
            <IconButton size="small" icon="grip" label={t('{0} 열 너비', column.text)} onPress={startResize} />
            <ColumnResizer className="surface-markdown-resizer" aria-label={t('{0} 열 너비', column.text)} />
          </>}
        </div>}
      </Column>)}</TableHeader>
      <TableBody>{body.map(row => <Row key={row.id} id={row.id}>{row.cells.map((cell, column) => <Cell key={columns[column].id}>
        <StableMarkdownContent nodes={cell} scope={row.id + columns[column].id} />
      </Cell>)}</Row>)}</TableBody>
    </Table>
  </ResizableTableContainer></MarkdownContinuity>;
}
