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
  return link ? <><span>{nodes}</span><IconButton className="surface-markdown-linked-sort" label={text} icon="down" onPress={sort} /></>
    : <Button onPress={sort}>{nodes}{direction && <Icon className="surface-markdown-sort-icon" name="down" />}</Button>;
}
/** Markdown-only composition until the shared table package is available. */
export function MarkdownTable({ head, rows, context, position }: {
  head: string[]; rows: string[][]; context: MarkdownContext; position: number;
}) {
  const key = JSON.stringify(head), { value, set, memory } = useMarkdownTable(key);
  const box = useRef<HTMLDivElement>(null), transaction = useRef<{ widths: Map<Key, ColumnSize>; cancelled: boolean } | null>(null);
  const scrollKey = JSON.stringify([context.project, context.scope, position]);
  useLayoutEffect(() => { if (box.current) box.current.scrollLeft = memory.scrolls.get(scrollKey) ?? 0; }, [memory, scrollKey]);
  const columns = head.map((raw, id) => { const nodes = markdownInline(raw, context); return { id, nodes, ...summary(nodes) }; });
  const body = rows.map((row, id) => {
    const cells = head.map((_, column) => markdownInline(row[column] ?? '', context));
    return { id, cells, text: cells.map(cell => summary(cell).text) };
  });
  const { sort, widths } = value;
  if (sort) body.sort((a, b) => compare(a.text[Number(sort.column)], b.text[Number(sort.column)])
    * (sort.direction === 'ascending' ? 1 : -1) || a.id - b.id);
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
      <TableHeader>{columns.map(column => <Column key={column.id} id={column.id} isRowHeader={column.id === 0}
        width={widths.get(column.id)} defaultWidth={column.id === head.length - 1 ? '1fr' : 180} minWidth={64}
        textValue={column.text} render={props => <th {...props as ComponentPropsWithRef<'th'>} aria-sort={sort?.column === column.id ? sort.direction : 'none'} />}>
        {({ startResize }) => <div className="surface-markdown-head">
          <HeaderLabel {...column} direction={sort?.column === column.id ? sort.direction : undefined}
            sort={() => set({ ...value, sort: nextSort(sort, column.id) })} />
          {column.id < head.length - 1 && <>
            <IconButton size="small" icon="grip" label={t('{0} 열 너비', column.text)} onPress={startResize} />
            <ColumnResizer className="surface-markdown-resizer" aria-label={t('{0} 열 너비', column.text)} />
          </>}
        </div>}
      </Column>)}</TableHeader>
      <TableBody>{body.map(row => <Row key={'row-' + row.id} id={'row-' + row.id}>{row.cells.map((cell, column) => <Cell key={column}>{cell}</Cell>)}</Row>)}</TableBody>
    </Table>
  </ResizableTableContainer></MarkdownContinuity>;
}
