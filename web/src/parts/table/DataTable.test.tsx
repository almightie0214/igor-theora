import { useState } from 'react';
import type { Selection } from 'react-aria-components';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Button, IconButton, TextInput } from '../controls';
import { DataTable } from './DataTable';
import { SectionHeader } from './SectionHeader';
import { TablePreferences, TablePreferencesProvider } from './preferences';
import { TablePublicationContext } from './types';
import type { DataTableProps, TableColumn, TableItem, TableRow } from './types';

type Value = { title: string; amount: number };
const columns: readonly TableColumn<Value>[] = [
  { id: 'title', label: '제목', minWidth: 100, render: value => value.title, sortValue: value => value.title, rowHeader: true },
  { id: 'amount', label: '사용량', minWidth: 64, width: 100, render: value => value.amount, sortValue: value => value.amount, firstDirection: 'descending' },
];
const rows: TableRow<Value>[] = [
  { id: 'a', textValue: 'Alpha', value: { title: 'Alpha', amount: 2 } },
  { id: 'b', textValue: 'Beta', value: { title: 'Beta', amount: 10 } },
  { id: 'c', textValue: 'Gamma', value: { title: 'Gamma', amount: 2 } },
];
const base = { label: 'Task', widthKey: 'table-test', columns, room: 'title', saved: ['amount'] };
const titles = () => screen.getAllByRole('rowheader').map(cell => cell.textContent);
function draw(props: Partial<DataTableProps<Value>> = {}, preferences = new TablePreferences()) {
  const element = (next: Partial<DataTableProps<Value>>) => <TablePreferencesProvider preferences={preferences}>
    <DataTable {...base} items={rows} {...next} />
  </TablePreferencesProvider>;
  const result = render(element(props));
  return { ...result, update: (next: Partial<DataTableProps<Value>>) => result.rerender(element(next)) };
}
it('sorts raw numbers stably in three states and keeps the header focus', async () => {
  const user = userEvent.setup();
  const preferences = new TablePreferences();
  const { update } = draw({}, preferences);
  const button = screen.getByRole('button', { name: '사용량' });
  await user.click(button);
  expect(titles()).toEqual(['Beta', 'Alpha', 'Gamma']);
  expect(screen.getByRole('columnheader', { name: /사용량/ }).getAttribute('aria-sort')).toBe('descending');
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter}');
  expect(titles()).toEqual(['Alpha', 'Gamma', 'Beta']);
  await user.keyboard(' ');
  expect(titles()).toEqual(['Alpha', 'Beta', 'Gamma']);
  await user.click(button);
  update({ items: [...rows, { id: 'd', textValue: 'Delta', value: { title: 'Delta', amount: 20 } }] });
  expect(titles()).toEqual(['Delta', 'Beta', 'Alpha', 'Gamma']);
  act(() => preferences.resetOrders());
  expect(titles()).toEqual(['Alpha', 'Beta', 'Gamma', 'Delta']);
});
it.each([false, true])('retains selection, focused descendant, input and scroll across 200 keyed rows (sorted: %s)', async sorted => {
  const user = userEvent.setup();
  const items = Array.from({ length: 200 }, (_, index) => ({
    id: `r${index}`, textValue: `Task ${index}`, value: { title: `Task ${index}`, amount: index },
  }));
  const editable: readonly TableColumn<Value>[] = [
    { ...columns[0], render: value => <TextInput label={value.title} defaultValue={value.title} /> }, columns[1],
  ];
  const { update } = draw({ items, columns: editable, selectionMode: 'multiple' });
  if (sorted) await user.click(screen.getByRole('button', { name: '사용량' }));
  const selected = screen.getByRole('row', { name: /Task 100/ });
  await user.click(within(selected).getByRole('gridcell'));
  expect(selected.getAttribute('aria-selected')).toBe('true');
  const input = screen.getByRole('textbox', { name: 'Task 100' });
  await user.click(input);
  expect(document.activeElement).toBe(input);
  await user.type(input, ' draft', { skipClick: true });
  expect(document.activeElement).toBe(input);
  const scroll = screen.getByRole('region');
  scroll.scrollLeft = 80;
  update({ items: items.map(item => item.id === 'r100' ? { ...item, value: { ...item.value, amount: 999 } } : item), columns: editable, selectionMode: 'multiple' });
  expect(screen.getByRole('textbox', { name: 'Task 100' })).toBe(input);
  expect(document.activeElement).toBe(input);
  expect((input as HTMLInputElement).value).toBe('Task 100 draft');
  expect(selected.getAttribute('aria-selected')).toBe('true');
  expect(scroll.scrollLeft).toBe(80);
  expect(screen.getByRole('gridcell', { name: '999' })).not.toBeNull();
});
it('moves between rows and cells with arrow keys, Home/End and selects with Space', async () => {
  const user = userEvent.setup();
  draw({ selectionMode: 'multiple' });
  await user.click(screen.getByRole('rowheader', { name: 'Alpha' }));
  await user.keyboard('{ArrowDown}');
  expect(screen.getByRole('row', { name: /Beta/ }).contains(document.activeElement)).toBe(true);
  await user.keyboard(' ');
  expect(screen.getByRole('row', { name: /Beta/ }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Control>}{End}{/Control}');
  expect(screen.getByRole('row', { name: /Gamma/ }).contains(document.activeElement)).toBe(true);
  await user.keyboard('{Control>}{Home}{/Control}');
  expect(screen.getByRole('row', { name: /Alpha/ }).contains(document.activeElement)).toBe(true);
});
it('collapses groups without sorting across boundaries or selecting the header', async () => {
  const user = userEvent.setup();
  const items: TableItem<Value>[] = [
    { type: 'group', id: 'g1', label: 'One', count: 2, rows: rows.slice(0, 2) },
    { type: 'group', id: 'g2', label: 'Two', rows: rows.slice(2), cells: { amount: '2/3' } },
  ];
  const actions: (string | number)[] = [];
  const { update } = draw({ items, selectionMode: 'single', onRowAction: key => actions.push(key) });
  await user.click(screen.getByRole('button', { name: '사용량' }));
  expect(titles()).toEqual(['One2', 'Beta', 'Alpha', 'Two', 'Gamma']);
  const toggle = screen.getByRole('button', { name: 'One 2' });
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByRole('rowheader', { name: 'Alpha' })).toBeNull();
  expect(screen.getByRole('row', { name: /One/ }).getAttribute('aria-selected')).not.toBe('true');
  update({ items, selectionMode: 'single' });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  await user.keyboard('{Enter}');
  expect(screen.getByRole('rowheader', { name: 'Alpha' })).not.toBeNull();
  expect(document.activeElement).toBe(toggle);
  expect(actions).toEqual([]);
});
it.each(['none', 'multiple'] as const)('keeps row and header actions independent with %s selection', async selectionMode => {
  const user = userEvent.setup();
  let actions = 0, filters = 0;
  const withActions: readonly TableColumn<Value>[] = [
    { ...columns[0], headerActions: <IconButton label="필터" icon="filter" onPress={() => { filters++; }} /> },
    { ...columns[1], kind: 'actions', render: () => <Button onPress={() => { actions++; }}>실행</Button> },
  ];
  draw({ columns: withActions, selectionMode });
  await user.hover(screen.getByRole('row', { name: /Alpha/ }));
  await user.click(screen.getAllByRole('button', { name: '실행' })[0]);
  await user.click(screen.getByRole('button', { name: '필터' }));
  expect(actions).toBe(1); expect(filters).toBe(1);
  expect(screen.getAllByRole('row').filter(row => row.getAttribute('aria-selected') === 'true')).toHaveLength(0);
  expect(titles()).toEqual(['Alpha', 'Beta', 'Gamma']);
});
it('activates a data row by keyboard without changing its key after sorting', async () => {
  const user = userEvent.setup();
  const actions: (string | number)[] = [];
  draw({ onRowAction: key => actions.push(key) });
  await user.click(screen.getByRole('button', { name: '사용량' }));
  await user.click(screen.getByRole('rowheader', { name: 'Beta' }));
  expect(actions).toEqual(['b']);
  await user.keyboard('{Enter}');
  expect(actions).toEqual(['b', 'b']);
});

it('exposes a section heading, description and its keyboard action', async () => {
  let added = 0;
  const user = userEvent.setup();
  render(<SectionHeader title="모델" description="사용할 모델을 고릅니다."
    actions={<IconButton label="추가" icon="plus" onPress={() => { added++; }} />} />);
  expect(screen.getByRole('heading', { name: '모델', level: 2 })).not.toBeNull();
  expect(screen.getByText('사용할 모델을 고릅니다.')).not.toBeNull();
  await user.tab(); await user.keyboard('{Enter}');
  expect(added).toBe(1);
});

function ControlledSelection({ actions }: { actions: (string | number)[] }) {
  const [selectedKeys, setSelectedKeys] = useState<Selection>(new Set());
  return <DataTable {...base} items={rows} selectionMode="single" selectionBehavior="replace"
    selectedKeys={selectedKeys} onSelectionChange={setSelectedKeys} onRowAction={key => actions.push(key)} />;
}
it('keeps repeated Enter actions active before and after controlled single selection while Space only selects', async () => {
  const user = userEvent.setup(), actions: (string | number)[] = [];
  render(<ControlledSelection actions={actions} />);
  const row = screen.getByRole('row', { name: /Alpha/ }); row.focus();
  await user.keyboard('{Enter}'); expect(actions).toEqual(['a']);
  await user.keyboard(' '); expect(row.getAttribute('aria-selected')).toBe('true'); expect(actions).toEqual(['a']);
  await user.keyboard('{Enter}{Enter}'); expect(actions).toEqual(['a', 'a', 'a']);
  await user.keyboard('{ArrowDown}'); expect(screen.getByRole('row', { name: /Beta/ }).contains(document.activeElement)).toBe(true);
});
it('renders controlled folds only from the parent, notifies once with an immutable next Set, and accepts external changes', async () => {
  const user = userEvent.setup(), initial = new Set<string | number>(['g1']), notices: Set<string | number>[] = [];
  const items: TableItem<Value>[] = [
    { type: 'group', id: 'g1', label: 'One', rows: rows.slice(0, 2) },
    { type: 'group', id: 'g2', label: 'Two', rows: rows.slice(2) },
  ];
  const props = { items, collapsedKeys: initial, onCollapsedChange: (keys: Set<string | number>) => { notices.push(keys); } };
  const { update } = draw(props);
  expect(titles()).toEqual(['One', 'Two', 'Gamma']);
  const toggle = screen.getByRole('button', { name: 'One' }); await user.click(toggle);
  expect(notices).toHaveLength(1); expect([...notices[0]]).toEqual([]); expect([...initial]).toEqual(['g1']);
  expect(toggle.getAttribute('aria-expanded')).toBe('false'); expect(titles()).toEqual(['One', 'Two', 'Gamma']);
  update({ ...props, collapsedKeys: notices[0] });
  expect(toggle.getAttribute('aria-expanded')).toBe('true'); expect(titles()).toEqual(['One', 'Alpha', 'Beta', 'Two', 'Gamma']);
  await user.click(screen.getByRole('button', { name: '사용량' }));
  expect(titles()).toEqual(['One', 'Beta', 'Alpha', 'Two', 'Gamma']);
  update({ ...props, collapsedKeys: new Set(['g2']) });
  expect(titles()).toEqual(['One', 'Beta', 'Alpha', 'Two']); expect(notices).toHaveLength(1);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '사용량' }));
});
it('publishes only current Aria rows after their DOM is connected, including empty and folded collections', () => {
  const publications: string[][] = [];
  const publish = (scroll: HTMLElement, ready: boolean | null) => {
    if (ready) publications.push([...scroll.querySelectorAll('tr[data-key] [role=rowheader]')].map(node => node.textContent ?? ''));
  };
  const element = (items: readonly TableItem<Value>[], collapsedKeys = new Set<string | number>()) =>
    <TablePublicationContext value={publish}><DataTable {...base} items={items} collapsedKeys={collapsedKeys} /></TablePublicationContext>;
  const view = render(element(rows));
  expect(publications.at(-1)).toEqual(['Alpha', 'Beta', 'Gamma']);
  const grid = screen.getByRole('grid');
  publications.length = 0;
  view.rerender(element([rows[1]]));
  expect(screen.getByRole('grid')).toBe(grid);
  expect(publications.length).toBeGreaterThan(0);
  expect(publications.every(values => values.join() === 'Beta')).toBe(true);
  publications.length = 0;
  view.rerender(element([{ ...rows[1], value: { title: 'Changed Beta', amount: 11 } }]));
  expect(publications.length).toBeGreaterThan(0);
  expect(publications.every(values => values.join() === 'Changed Beta')).toBe(true);
  publications.length = 0;
  view.rerender(element([])); expect(publications.at(-1)).toEqual([]);
  publications.length = 0;
  view.rerender(element([{ type: 'group', id: 'g', label: 'Fold', rows }], new Set(['g'])));
  expect(publications.at(-1)).toEqual(['Fold']);
});

it('announces a supplied empty state', () => {
  draw({ items: [], emptyState: '비어 있음' });
  expect(screen.getByText('비어 있음')).not.toBeNull();
});
