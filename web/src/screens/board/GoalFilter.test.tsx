import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, expect, it } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage } from '../../app/language';
import { GoalFilter } from './GoalFilter';
import { goalKey } from './model';
import type { BoardTask } from './model';

applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
// happy-dom 21's window.Document is not the base class of its own HTMLDocument.
// React Aria checks this native relationship before respecting an already focused child.
const documentConstructor = window.Document;
beforeAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }); });
afterAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }); });

const alpha = goalKey({ project: 'A', id: 'alpha' });
const beta = goalKey({ project: 'A', id: 'beta' });
const projects = [{ id: 'A', name: 'Project', prefix: 'AL' }];
const tasks: readonly BoardTask[] = [
  { project: 'A', goal: 'alpha', id: 'one', status: 'running', goal_title: 'Alpha <Goal>', goal_seq: 7 },
  { project: 'A', goal: 'alpha', id: 'two', status: 'ready', goal_title: 'Alpha <Goal>', goal_seq: 7 },
  { project: 'A', goal: 'beta', id: 'three', status: 'pending', goal_title: 'Beta', goal_seq: 12 },
];
function Harness({ rows = tasks, initial = new Set<string>() }: { rows?: readonly BoardTask[]; initial?: Set<string> }) {
  const [selected, setSelected] = useState(initial);
  return <>
    <GoalFilter tasks={rows} projects={projects} selected={selected} onChange={setSelected} />
    <output data-testid="selection">{JSON.stringify([...selected].sort())}</output>
    <button>Outside</button>
  </>;
}
function selection() { return JSON.parse(screen.getByTestId('selection').textContent || '[]') as string[]; }
function selectableOptions() { return screen.queryAllByRole('option').filter(option => option.hasAttribute('aria-selected')); }
function active(input: HTMLElement) { return document.getElementById(input.getAttribute('aria-activedescendant') || ''); }
async function open(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: /^Goal 필터/ }));
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' }) as HTMLInputElement;
  await waitFor(() => expect(document.activeElement).toBe(input));
  return input;
}

it('connects the combobox and multi-listbox, selects with input arrows/Enter and retains search and focus', async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const input = await open(user);
  const list = screen.getByRole('listbox', { name: 'Goal 필터 값' });
  expect(input.getAttribute('aria-controls')).toBe(list.id);
  expect(input.getAttribute('aria-autocomplete')).toBe('list');
  expect(input.getAttribute('aria-expanded')).toBe('true');
  expect(list.getAttribute('aria-multiselectable')).toBe('true');
  await user.type(input, 'aLpHa');
  expect(screen.getAllByRole('option')).toHaveLength(1);
  await user.keyboard('{ArrowDown}');
  expect(active(input)).toBe(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' }));
  await user.keyboard('{Enter}');
  expect(selection()).toEqual([alpha]);
  expect(screen.getByRole('option', { selected: true }).contains(screen.getByTitle('AL-7 | Alpha <Goal>'))).toBe(true);
  expect(input.value).toBe('aLpHa');
  expect(document.activeElement).toBe(input);
  expect(screen.getByRole('dialog')).toBeTruthy();
  await user.keyboard('{Enter}');
  expect(selection()).toEqual([]);
  await user.clear(input);
  await user.keyboard('{ArrowDown}{ArrowDown}');
  expect(active(input)).toBe(screen.getByRole('option', { name: 'AL-12 | Beta' }));
  await user.keyboard('{ArrowUp}{Enter}');
  expect(selection()).toEqual([alpha]);
  expect(screen.getByRole('button', { name: 'Goal 필터 · 1개 선택' }).getAttribute('aria-pressed')).toBe('true');
  await user.type(input, 'Beta');
  await user.keyboard('{ArrowUp}{Enter}');
  expect(selection()).toEqual([alpha, beta]);
  expect(input.value).toBe('Beta');
  await user.clear(input);
  expect(screen.getAllByRole('option', { selected: true })).toHaveLength(2);
});

it('toggles multiple values by click and list Enter/Space without closing or clearing other selections', async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const input = await open(user);
  const first = screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' });
  const second = screen.getByRole('option', { name: 'AL-12 | Beta' });
  await user.click(first);
  await user.click(second);
  expect(selection()).toEqual([alpha, beta]);
  expect(screen.getAllByRole('option', { selected: true })).toHaveLength(2);
  expect(document.activeElement).toBe(input);
  // Autocomplete uses virtual focus; assistive technology may send keys to the option itself.
  fireEvent.keyDown(first, { key: ' ' });
  fireEvent.keyUp(first, { key: ' ' });
  expect(selection()).toEqual([beta]);
  fireEvent.keyDown(second, { key: 'Enter' });
  fireEvent.keyUp(second, { key: 'Enter' });
  expect(selection()).toEqual([]);
  expect(screen.getByRole('dialog')).toBeTruthy();
});

it('counts pre-Goal-filter rows and keeps missing selected values checked at zero across updates and reopening', async () => {
  const user = userEvent.setup();
  const { rerender } = render(<Harness initial={new Set([alpha])} />);
  const input = await open(user);
  expect(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' }).querySelector('small')?.textContent).toBe('2');
  expect(screen.getByRole('option', { name: 'AL-12 | Beta' }).querySelector('small')?.textContent).toBe('1');
  await user.type(input, 'AL-7');
  rerender(<Harness rows={[tasks[2]]} />);
  const missing = screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>', selected: true });
  expect(missing.querySelector('small')?.textContent).toBe('0');
  expect(missing.getAttribute('aria-disabled')).not.toBe('true');
  expect(input.value).toBe('AL-7');
  expect(document.activeElement).toBe(input);
  expect(screen.getByRole('combobox')).toBe(input);
  await user.keyboard('{Escape}');
  await open(user);
  expect(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>', selected: true }).querySelector('small')?.textContent).toBe('0');
  await user.click(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' }));
  expect(selection()).toEqual([]);
  expect(screen.queryByRole('option', { name: 'AL-7 | Alpha <Goal>' })).toBeNull();
  rerender(<Harness rows={tasks} />);
  expect(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' }).querySelector('small')?.textContent).toBe('2');
  rerender(<Harness rows={[...tasks, { ...tasks[0], project: 'B' }]} />);
  await user.click(screen.getByRole('option', { name: 'AL-7 | Alpha <Goal>' }));
  await user.click(screen.getByRole('option', { name: 'G-7 | Alpha <Goal>' }));
  expect(selection()).toEqual([alpha, goalKey({ project: 'B', id: 'alpha' })]);
});

it('clears only the controlled Goal selection and safely handles searches with no results or rows', async () => {
  const user = userEvent.setup();
  const { rerender } = render(<Harness initial={new Set([alpha, beta])} />);
  const input = await open(user);
  await user.type(input, 'not a value');
  expect(selectableOptions()).toHaveLength(0);
  await user.keyboard('{ArrowDown}{ArrowUp}{Enter}');
  expect(selection()).toEqual([alpha, beta]);
  await user.click(screen.getByRole('button', { name: '지우기' }));
  expect(selection()).toEqual([]);
  expect(input.value).toBe('not a value');
  expect(screen.getByRole('dialog')).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Goal 필터' }).getAttribute('aria-pressed')).toBe('false');
  rerender(<Harness rows={[]} />);
  await user.clear(input);
  expect(selectableOptions()).toHaveLength(0);
  await user.keyboard('{ArrowDown}{Enter}');
  expect(selection()).toEqual([]);
});

it('dismisses on first Escape or outside press, preserves selection and restores trigger focus', async () => {
  const user = userEvent.setup();
  render(<Harness initial={new Set([alpha])} />);
  const trigger = screen.getByRole('button', { name: 'Goal 필터 · 1개 선택' });
  const input = await open(user);
  await user.type(input, 'Alpha');
  await user.keyboard('{ArrowDown}{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(selection()).toEqual([alpha]);
  await open(user);
  await user.click(screen.getByRole('button', { name: 'Outside' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(selection()).toEqual([alpha]);
});

it('does not select on composing Enter', async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const input = await open(user);
  await user.type(input, 'Alpha');
  await user.keyboard('{ArrowDown}');
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
  fireEvent.keyUp(input, { key: 'Enter', isComposing: true });
  expect(selection()).toEqual([]);
  await user.keyboard('{Enter}');
  expect(selection()).toEqual([alpha]);
});
