import { useMemo } from 'react';
import type { ComponentPropsWithRef, ReactNode } from 'react';
import { Cell, Column, ResizableTableContainer, Row, Table, TableBody, TableHeader } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, Icon, StatusIndicator } from '../../parts/controls';
import { PublishedTable } from '../../parts/table/TableBody';
import { useTablePreferences } from '../../parts/table/preferences';
import { useTableResize } from '../../parts/table/resize';
import { ResizeHandle } from '../../parts/table/ResizeHandle';
import { useSizing } from '../../parts/table/useSizing';
import { configurationKey, fitWidths, sumWidths } from '../../parts/table/widths';
import type { WidthColumn, WidthConfig } from '../../parts/table/widths';
import '../../parts/table/table.css';
import { TimeTag } from '../../parts/controls';
import { decisionVerdictLabel, decisionVerdictTone, sortDecisionRows } from './model';
import type { DecisionRow, DecisionSortField, DecisionSortOrder } from './types';

type DecisionColumn = WidthColumn & {
  readonly id: DecisionSortField;
  readonly kind?: 'id' | 'title' | 'meta';
  readonly rowHeader?: boolean;
};

type Props = {
  rows: readonly DecisionRow[];
  settled?: boolean;
  order?: DecisionSortOrder;
  selectedSeq?: string;
  onSort: (field: DecisionSortField) => void;
  onOpen: (row: DecisionRow) => void;
  now: number;
  empty: ReactNode;
};

function decisionColumns(): readonly DecisionColumn[] {
  return [
    { id: 'seq', label: t('D번호'), minWidth: 64, width: 96, kind: 'id' },
    { id: 'goal', label: 'Goal', minWidth: 96, width: 160 },
    { id: 'task', label: 'Task', minWidth: 96, width: 160 },
    { id: 'situation', label: t('상황'), minWidth: 200, kind: 'title', rowHeader: true },
    { id: 'choice', label: t('고른 것'), minWidth: 96, width: 160 },
    { id: 'verdict', label: t('판정'), minWidth: 96, width: 96 },
    { id: 'at', label: t('시각'), minWidth: 96, width: 115, kind: 'meta' },
  ];
}

function rowCells(row: DecisionRow, now: number): Record<DecisionSortField, ReactNode> {
  const goal = row.goal_title || row.goal;
  const task = row.task_title || row.task;
  return {
    seq: `D${row.seq}`,
    goal: <span data-user title={row.goal_title || undefined}>{goal}</span>,
    task: <span data-user title={row.task_title || undefined}>{task}</span>,
    situation: <span data-user>{row.situation}</span>,
    choice: <span data-user>{row.choice}</span>,
    verdict: <StatusIndicator status={decisionVerdictTone(row.verdict)} label={decisionVerdictLabel(row.verdict)} />,
    at: <TimeTag at={row.at} now={now} />,
  };
}

type DecisionTableItem = {
  readonly id: string;
  readonly textValue: string;
  readonly value: DecisionRow;
};

function renderDecisionRow(
  item: DecisionTableItem,
  columns: readonly DecisionColumn[],
  now: number,
  onOpen: (row: DecisionRow) => void,
  selectedSeq: string,
) {
  const cells = rowCells(item.value, now);
  const selected = Boolean(selectedSeq) && item.id === selectedSeq;
  return <Row
    id={item.id}
    textValue={item.textValue}
    className="table-row"
    render={dom => {
      const trProps = dom as ComponentPropsWithRef<'tr'>;
      return <tr
        {...trProps}
        data-decision-row={item.id}
        data-selected={selected || undefined}
        aria-selected={selected ? 'true' : 'false'}
        aria-labelledby={undefined}
        aria-label={item.textValue}
        onKeyDown={event => {
          if (!event.defaultPrevented && event.target === event.currentTarget && event.key === ' ') {
            event.preventDefault();
            onOpen(item.value);
            return;
          }
          trProps.onKeyDown?.(event);
        }}
      />;
    }}
  >
    {columns.map(column => <Cell key={column.id} data-column={column.id} data-kind={column.kind}>
      <div className="table-cell-content">{cells[column.id]}</div>
    </Cell>)}
  </Row>;
}

export function DecisionTable(props: Props) {
  const columns = useMemo(() => decisionColumns(), []);
  const config: WidthConfig = useMemo(() => ({
    columns,
    widthKey: 'decisions',
    room: 'situation',
    saved: columns.filter(column => column.id !== 'situation').map(column => column.id),
  }), [columns]);
  return <SizedDecisionTable key={configurationKey(config)} config={config} columns={columns} {...props} />;
}

function SizedDecisionTable({ config, columns, rows, settled = true, order, selectedSeq = '', onSort, onOpen, now, empty }: Props & {
  config: WidthConfig;
  columns: readonly DecisionColumn[];
}) {
  const { preferences, widths } = useTablePreferences(config);
  const sorted = useMemo(() => sortDecisionRows(rows, order), [rows, order]);
  const items = useMemo(() => sorted.map(row => ({
    id: row.seq,
    textValue: `D${row.seq} · ${row.situation} · ${decisionVerdictLabel(row.verdict)}`,
    value: row,
  })), [sorted]);
  const { ref, layout } = useSizing(config, items.length);
  const fitted = useMemo(() => fitWidths(config, layout.area, widths, layout.content, layout.heads), [config, layout, widths]);
  const resize = useTableResize(config, fitted, layout, values => preferences.setWidths(config, values));

  return <div
    ref={ref}
    className="table-scroll decision-table"
    tabIndex={0}
    role="region"
    aria-label={t('{0} 표 가로 스크롤', t('결정'))}
    onPointerDownCapture={resize.clearClick}
    onClickCapture={event => {
      if (resize.consumeClick()) {
        event.preventDefault();
        event.stopPropagation();
      }
    }}
  >
    <ResizableTableContainer className="table-container" onResize={resize.change} onResizeEnd={resize.commit}>
      <Table
        aria-label={t('결정')}
        className="data-table"
        style={{ width: sumWidths(resize.values) }}
        selectionMode="none"
        render={(dom, { state }) => (
          <PublishedTable
            {...dom as ComponentPropsWithRef<'table'>}
            collection={state.collection}
            rows={items}
            columnCount={settled ? columns.length : -1}
          />
        )}
        sortDescriptor={order}
        onSortChange={descriptor => onSort(String(descriptor.column) as DecisionSortField)}
        onRowAction={key => {
          const item = items.find(entry => entry.id === String(key));
          if (item) onOpen(item.value);
        }}
      >
        <TableHeader columns={columns} dependencies={[resize.values, order]}>
          {column => <Column
            id={column.id}
            textValue={column.label}
            width={resize.values[column.id]}
            minWidth={column.minWidth}
            allowsSorting
            isRowHeader={column.rowHeader}
            className="table-column"
            data-column={column.id}
          >
            <div className="table-heading">
              <Button className="table-sort" onPress={() => onSort(column.id)}>
                <span className="table-column-label">{column.label}</span>
                <span className="table-sort-mark" data-active={order?.column === column.id || undefined}>
                  <Icon name="down" className={order?.direction === 'ascending' ? 'table-up' : ''} />
                </span>
              </Button>
            </div>
            {column.id !== columns.at(-1)?.id && (
              <ResizeHandle config={config} column={column.id} values={resize.values} layout={layout} resize={resize} />
            )}
          </Column>}
        </TableHeader>
        <TableBody items={items} dependencies={[columns, sorted, now, selectedSeq]} renderEmptyState={() => empty}>
          {item => renderDecisionRow(item, columns, now, onOpen, selectedSeq)}
        </TableBody>
      </Table>
    </ResizableTableContainer>
  </div>;
}
