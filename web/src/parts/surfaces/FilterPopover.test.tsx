import { useState } from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, expect, it } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage } from '../../app/language';
import { FilterPopover } from './FilterPopover';
import type { FilterOption } from './FilterPopover';

applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
const documentConstructor = window.Document;
beforeAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }); });
afterAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }); });

const items: readonly FilterOption[] = [
  { id: 'proj/alpha:1', label: 'AL-1 | Alpha', count: 3 },
  { id: 'proj/beta:2', label: 'AL-2 | Beta', count: 0 },
];

function Harness({ searchable = true, initial = new Set<string>() }: { searchable?: boolean; initial?: Set<string> }) {
  const [selected, setSelected] = useState(initial);
  return <>
    <FilterPopover label="Goal" options={items} selected={selected} onChange={setSelected} searchable={searchable} />
    <output data-testid="picked">{JSON.stringify([...selected].sort())}</output>
  </>;
}

it('filters options, toggles encoded keys, clears selection, and returns focus to trigger on Escape', async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const trigger = screen.getByRole('button', { name: 'Goal 필터' });
  await user.click(trigger);
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await waitFor(() => expect(document.activeElement).toBe(input));
  await user.type(input, 'alpha');
  expect(screen.getAllByRole('option')).toHaveLength(1);
  await user.keyboard('{ArrowDown}{Enter}');
  expect(JSON.parse(screen.getByTestId('picked').textContent || '[]')).toEqual(['proj/alpha:1']);
  expect(screen.getByRole('button', { name: 'Goal 필터 · 1개 선택' }).getAttribute('aria-pressed')).toBe('true');
  await user.click(screen.getByRole('button', { name: '지우기' }));
  expect(JSON.parse(screen.getByTestId('picked').textContent || '[]')).toEqual([]);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it('supports non-searchable option lists with direct keyboard selection', async () => {
  const user = userEvent.setup();
  render(<Harness searchable={false} />);
  const trigger = screen.getByRole('button', { name: 'Goal 필터' });
  await user.click(trigger);
  expect(screen.queryByRole('combobox')).toBeNull();
  const beta = screen.getByRole('option', { name: 'AL-2 | Beta' });
  await user.keyboard('{End} ');
  expect(beta.getAttribute('aria-selected')).toBe('true');
  expect(JSON.parse(screen.getByTestId('picked').textContent || '[]')).toEqual(['proj/beta:2']);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});
