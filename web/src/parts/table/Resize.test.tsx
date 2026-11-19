import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
}));
import { DataTable } from './DataTable';
import { TablePreferences, TablePreferencesProvider } from './preferences';
import type { TableColumn } from './types';

const columns: readonly TableColumn<string>[] = [
  { id: 'id', label: 'ID', minWidth: 64, width: 120, render: value => value, sortValue: value => value },
  { id: 'title', label: '제목', minWidth: 100, render: value => value },
  { id: 'amount', label: '사용량', minWidth: 60, render: () => 1 },
];
const config = { widthKey: 'resize-test', columns, room: 'title', saved: ['id', 'amount'] };
const items = [{ id: 'one', textValue: 'One', value: 'One' }];
function setup(memory?: 'local' | 'page') {
  const data = new Map<string, string>(), writes: string[] = [];
  const preferences = new TablePreferences({ getItem: key => data.get(key) ?? null,
    setItem: (key, value) => { data.set(key, value); writes.push(key); } });
  function View({ changed = false }: { changed?: boolean }) {
    return <TablePreferencesProvider preferences={preferences}>
      <DataTable {...config} memory={memory} label="Task" items={changed ? [...items] : items} selectionMode="single" />
    </TablePreferencesProvider>;
  }
  return { ...render(<View />), View, data, writes, preferences };
}
const handle = () => screen.getByRole('slider', { name: /ID 열 너비/ }) as HTMLInputElement;
const width = () => Number(handle().value);

it('resizes with arrows and Shift, Home/End, saves only configured columns and restores on remount', async () => {
  const user = userEvent.setup();
  const { rerender, View, data, writes } = setup();
  act(() => handle().focus());
  const start = width();
  await user.keyboard('{ArrowRight}');
  expect(width()).toBe(start + 10);
  await user.keyboard('{Shift>}{ArrowRight}{/Shift}');
  expect(width()).toBe(start + 60);
  expect(JSON.parse(data.get('theora.table.resize-test')!)).toEqual({ id: start + 60, amount: 60 });
  await user.keyboard('{Home}');
  expect(width()).toBe(64);
  await user.keyboard('{End}');
  expect(width()).toBeGreaterThanOrEqual(64);
  expect(writes.length).toBeGreaterThan(0);
  const end = width();
  rerender(<></>);
  rerender(<View />);
  expect(width()).toBe(end);
});
it('cancels a pending keyboard resize with Escape without saving or sorting', async () => {
  const user = userEvent.setup();
  const { writes } = setup();
  act(() => handle().focus());
  const before = width();
  fireEvent.keyDown(handle(), { key: 'ArrowRight' });
  expect(width()).toBe(before + 10);
  await user.keyboard('{Escape}');
  expect(width()).toBe(before);
  expect(writes).toHaveLength(0);
  expect(screen.getByRole('columnheader', { name: /^ID/ }).getAttribute('aria-sort')).not.toBe('ascending');
  await user.keyboard('{ArrowRight}');
  expect(width()).toBe(before + 10);
  expect(writes).toHaveLength(1);
});
// happy-dom MouseEvent lacks pageX/pageY; supply the event's page coordinates, not DOM/layout doubles.
function pointer(type: string, target: Document | Element | Window, x: number) {
  const event = new PointerEvent(type, { pointerId: 1, pointerType: 'mouse', button: 0, bubbles: true, clientX: x });
  Object.defineProperties(event, { pageX: { value: x }, pageY: { value: 0 } });
  fireEvent(target, event);
}

it.each(['pointerup', 'pointercancel', 'Escape'])('handles pointer drag and %s across a same-key data update', async end => {
  const { rerender, View, writes, data } = setup();
  const resizer = handle().parentElement!;
  const before = width();
  pointer('pointerdown', resizer, 100);
  pointer('pointermove', document, 140);
  expect(width()).toBe(before + 40);
  rerender(<View changed />);
  expect(width()).toBe(before + 40);
  if (end === 'Escape') {
    fireEvent.keyDown(handle(), { key: 'Escape' });
    pointer('pointermove', document, 180);
    pointer('pointerup', document, 180);
  } else pointer(end, document, 140);
  if (end !== 'pointerup') {
    expect(width()).toBe(before);
    expect(writes).toHaveLength(0);
  } else {
    expect(width()).toBe(before + 40);
    expect(JSON.parse(data.get('theora.table.resize-test')!).id).toBe(before + 40);
  }
  fireEvent.click(screen.getByRole('rowheader', { name: 'One' }));
  expect(screen.getByRole('row', { name: /One/ }).getAttribute('aria-selected')).not.toBe('true');
});
it('does not store an unchanged pointer gesture or consume the next keyboard sort', async () => {
  const user = userEvent.setup();
  const { writes } = setup();
  pointer('pointerdown', handle().parentElement!, 100);
  pointer('pointerup', document, 100);
  expect(writes).toHaveLength(0);
  act(() => handle().focus());
  await user.keyboard('{ArrowRight}');
  await user.tab({ shift: true });
  await user.keyboard('{Enter}');
  expect(screen.getByRole('columnheader', { name: /^ID/ }).getAttribute('aria-sort')).toBe('ascending');
});

it('keeps page-only widths without writing browser storage', async () => {
  const user = userEvent.setup();
  const { rerender, View, writes } = setup('page');
  act(() => handle().focus());
  await user.keyboard('{ArrowRight}');
  const current = width();
  rerender(<></>); rerender(<View />);
  expect(width()).toBe(current);
  expect(writes).toHaveLength(0);
});
