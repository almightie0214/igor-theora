import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { useState } from 'react';
import { Button } from '../controls';
import { Menu, Popover, SelectionList } from './Menu';

const items = [{ id: 'first', label: '첫 항목' }, { id: 'disabled', label: '불가', isDisabled: true, description: '처리 중' },
  { id: 'last', label: '마지막 항목' }];

it('opens a menu, navigates enabled items, selects once, and restores the trigger after selection and Escape', async () => {
  const user = userEvent.setup(), actions: unknown[] = [];
  render(<Menu trigger={<Button>동작</Button>} label="동작 메뉴" items={items} onAction={key => actions.push(key)} />);
  const trigger = screen.getByRole('button', { name: '동작' });
  await user.tab(); await user.keyboard('{Enter}');
  expect(screen.getByRole('menu')).toBeTruthy();
  // happy-dom leaves initial overlay focus on its container; enter the list through Tab.
  // Initial automatic item focus is also checked in an actual Chromium browser.
  await user.tab();
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: '첫 항목' })));
  await user.keyboard('{ArrowDown}');
  expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: '마지막 항목' }));
  await user.keyboard('{Home}{End}{Enter}');
  expect(actions).toEqual(['last']);
  await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  await user.keyboard(' '); await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it('dismisses a popover with Escape and outside press without activating its content', async () => {
  const user = userEvent.setup();
  render(<><Button>바깥</Button><Popover title="상세" trigger={<Button>열기</Button>}><Button>안쪽</Button></Popover></>);
  const trigger = screen.getByRole('button', { name: '열기' });
  await user.click(trigger);
  expect(screen.getByRole('dialog', { name: '상세' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: '바깥', hidden: true }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('selects a list option with arrows and keeps the selected value on reopening', async () => {
  function Example() {
    const [key, setKey] = useState<string | number | null>('first');
    return <SelectionList label="언어" items={items} selectedKey={key} onSelectionChange={setKey} />;
  }
  const user = userEvent.setup();
  render(<Example />);
  const trigger = screen.getByRole('button');
  await user.click(trigger);
  await user.tab();
  await user.keyboard('{End}{Enter}');
  await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
  expect(trigger.textContent).toContain('마지막 항목');
  await user.click(trigger);
  expect(screen.getByRole('option', { name: '마지막 항목' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});
