import { useMemo } from 'react';
import type { ComponentPropsWithRef, ReactNode } from 'react';
import { Cell, Column, ResizableTableContainer, Row, Table, TableBody, TableHeader } from 'react-aria-components';
import type { SortDescriptor } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, Icon } from '../../parts/controls';
import { PublishedTable } from '../../parts/table/TableBody';
import { useTablePreferences } from '../../parts/table/preferences';
import { useTableResize } from '../../parts/table/resize';
import { ResizeHandle } from '../../parts/table/ResizeHandle';
import { useSizing } from '../../parts/table/useSizing';
import { configurationKey, fitWidths, sumWidths } from '../../parts/table/widths';
import type { WidthConfig } from '../../parts/table/widths';
import '../../parts/table/table.css';
import { columnsFor, groupCells, taskCells } from './cells';
import type { ColumnSpec } from './cells';
import { GoalFilter } from './GoalFilter';
import { groupKey, taskKey } from './types';
import type { DonePage, Group, SortField, Task } from './types';

type ItemValue = { task: Task } | { group: Group };
type Item = { id: string; textValue: string; value: ItemValue };
type Props = {
  data: DonePage; grouped: boolean; sort: SortDescriptor; onSort: (field: SortField) => void;
  expanded: ReadonlySet<string>; onToggle: (key: string) => void; onOpen: (task: Task) => void;
  selected: ReadonlyMap<string, string>; onFilter: (values: ReadonlyMap<string, string>) => void;
  selectedTask?: string; now: number; empty: ReactNode;
};
function flatten(data: DonePage, grouped: boolean, expanded: ReadonlySet<string>): Item[] {
  const toTaskItem = (task: Task): Item => ({ id: taskKey(task), textValue: task.title, value: { task } });
  if (!grouped) return data.rows.map(toTaskItem);
  return data.groups.flatMap(group => [
    { id: groupKey(group), textValue: group.goal_title, value: { group } },
    ...(expanded.has(groupKey(group)) ? group.rows.map(toTaskItem) : []),
  ]);
}
export function HistoryTable(props: Props) {
  const columns = useMemo(() => columnsFor(props.grouped), [props.grouped]);
  const config = useMemo(() => ({ columns, widthKey: props.grouped ? 'done-goals' : 'done', room: 'task',
    saved: columns.filter(column => column.id !== 'task').map(column => column.id) }), [columns, props.grouped]);
  return <SizedTable key={configurationKey(config)} config={config} columns={columns} {...props} />;
}
function SizedTable(props: Props & { config: WidthConfig; columns: readonly ColumnSpec[] }) {
  const { config, columns, data, grouped, sort, onSort, expanded, onToggle, onOpen, selected, onFilter, selectedTask = '', now, empty } = props;
  const { preferences, widths } = useTablePreferences(config);
  const items = useMemo(() => flatten(data, grouped, expanded), [data, grouped, expanded]);
  const { ref, layout } = useSizing(config, items.length);
  const fitted = useMemo(() => fitWidths(config, layout.area, widths, layout.content, layout.heads), [config, layout, widths]);
  const resize = useTableResize(config, fitted, layout, values => preferences.setWidths(config, values));
  return <div ref={ref} className="table-scroll" tabIndex={0} role="region" aria-label={t('{0} 표 가로 스크롤', t('작업 이력'))}
    onPointerDownCapture={resize.clearClick} onClickCapture={event => {
      if (resize.consumeClick()) { event.preventDefault(); event.stopPropagation(); }
    }}>
    <ResizableTableContainer className="table-container" onResize={resize.change} onResizeEnd={resize.commit}>
      <Table aria-label={t('작업 이력')} className="data-table" style={{ width: sumWidths(resize.values) }} selectionMode="none"
        render={(dom, { state }) => (
          <PublishedTable
            {...dom as ComponentPropsWithRef<'table'>}
            collection={state.collection}
            rows={items}
            columnCount={columns.length}
          />
        )}
        sortDescriptor={sort} onSortChange={value => onSort(String(value.column) as SortField)} onRowAction={key => {
          const item = items.find(entry => entry.id === key);
          if (item && 'task' in item.value) onOpen(item.value.task);
          if (item && 'group' in item.value) onToggle(item.id);
        }}>
        <TableHeader columns={columns} dependencies={[resize.values, sort, selected, data.goal_options]}>
          {column => <Column id={column.id} textValue={column.label} width={resize.values[column.id]} minWidth={column.minWidth}
            allowsSorting={!!column.sort} isRowHeader={column.rowHeader} className="table-column" data-column={column.id}>
            <div className="table-heading">
              {column.sort ? <Button className="table-sort" onPress={() => onSort(column.sort!)}>
                <span className="table-column-label">{column.label}</span><span className="table-sort-mark" data-active={sort.column === column.id || undefined}>
                  <Icon name="down" className={sort.direction === 'ascending' ? 'table-up' : ''} /></span>
              </Button> : <span className="table-column-label">{column.label}</span>}
              {column.id === 'goal' && <GoalFilter label={column.label} options={data.goal_options ?? []} selected={selected} onChange={onFilter} />}
            </div>
            {column.id !== columns.at(-1)?.id && <ResizeHandle config={config} column={column.id} values={resize.values} layout={layout} resize={resize} />}
          </Column>}
        </TableHeader>
        <TableBody items={items} dependencies={[columns, data, expanded, now, selectedTask]} renderEmptyState={() => empty}>
          {item => {
            const isGroup = 'group' in item.value;
            const isSelected = !isGroup && Boolean(selectedTask) && item.id === selectedTask;
            const cells = 'group' in item.value
              ? groupCells(item.value.group, data, expanded.has(item.id), () => onToggle(item.id), now)
              : taskCells(item.value.task, data, grouped, now);
            return <Row id={item.id} textValue={item.textValue}
              className={isGroup ? 'table-group' : 'table-row'} data-history-goal={isGroup ? item.id : undefined}
              data-task={!isGroup ? item.id : undefined}
              render={isGroup ? undefined : dom => {
                const trProps = dom as ComponentPropsWithRef<'tr'>;
                return <tr {...trProps} data-selected={isSelected || undefined} aria-selected={isSelected ? 'true' : 'false'} />;
              }}>
              {columns.map(column => <Cell key={column.id} data-column={column.id} data-kind={column.kind}>
                <div className="table-cell-content">{cells[column.id]}</div>
              </Cell>)}
            </Row>;
          }}
        </TableBody>
      </Table>
    </ResizableTableContainer>
  </div>;
}
