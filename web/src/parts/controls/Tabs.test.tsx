import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import type { Key } from 'react-aria-components';
import { Tabs, Segments } from './Tabs';

it('navigates named tabs with arrows and Home/End, skipping disabled tabs and preserving panel edits', async () => {
  const changes: Key[] = [];
  const user = userEvent.setup();
  render(<Tabs label="Task 상세" defaultSelectedKey="log" onSelectionChange={key => changes.push(key)} items={[
    { id: 'log', label: '로그', content: <input aria-label="지시" defaultValue="draft" /> },
    { id: 'overview', label: '개요', content: 'overview', isDisabled: true },
    { id: 'goal', label: 'Goal', content: 'goal' },
  ]} />);
  expect(screen.getByRole('tablist', { name: 'Task 상세' })).toBeTruthy();
  const log = screen.getByRole('tab', { name: '로그' });
  const goal = screen.getByRole('tab', { name: 'Goal' });
  await user.tab();
  expect(document.activeElement).toBe(log);
  await user.keyboard('{ArrowRight}');
  expect(document.activeElement).toBe(goal);
  expect(goal.getAttribute('aria-selected')).toBe('true');
  expect(screen.getByRole('tabpanel', { name: 'Goal' }).textContent).toBe('goal');
  expect(screen.queryByRole('textbox', { name: '지시' })).toBeNull();
  await user.keyboard('{Home}');
  await user.tab();
  await user.type(screen.getByRole('textbox', { name: '지시' }), ' text');
  await user.tab({ shift: true });
  await user.keyboard('{End}{Home}');
  expect((screen.getByRole('textbox', { name: '지시' }) as HTMLInputElement).value).toBe('draft text');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(log.getAttribute('aria-selected')).toBe('true');
  expect(changes).toEqual(['goal', 'log', 'goal', 'log']);
});

it('supports manual tab activation with Enter and Space', async () => {
  const user = userEvent.setup();
  render(<Tabs label="면" keyboardActivation="manual" items={[
    { id: 'a', label: 'A', content: 'one' }, { id: 'b', label: 'B', content: 'two' },
  ]} />);
  await user.tab();
  await user.keyboard('{ArrowRight}');
  expect(screen.getByRole('tab', { name: 'A' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Enter}');
  expect(screen.getByRole('tab', { name: 'B' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Home} ');
  expect(screen.getByRole('tab', { name: 'A' }).getAttribute('aria-selected')).toBe('true');
});

it('uses a named single-choice segment group, emits value changes, and skips disabled choices', async () => {
  const changes: string[] = [];
  const user = userEvent.setup();
  const items = [
    { id: 'status', label: '상태별', icon: 'list' as const },
    { id: 'goal', label: 'Goal별', icon: 'layers' as const, isDisabled: true },
    { id: 'graph', label: '그래프', icon: 'graph' as const },
  ];
  const { rerender } = render(<Segments label="보기" items={items} defaultValue="status" onChange={value => changes.push(value)} />);
  expect(screen.getByRole('radiogroup', { name: '보기' })).toBeTruthy();
  const status = screen.getByRole('radio', { name: '상태별' }) as HTMLInputElement;
  const graph = screen.getByRole('radio', { name: '그래프' }) as HTMLInputElement;
  await user.tab();
  expect(document.activeElement).toBe(status);
  await user.keyboard('{ArrowRight}');
  expect(document.activeElement).toBe(graph);
  expect(graph.checked).toBe(true);
  await user.keyboard('{ArrowLeft} ');
  expect(status.checked).toBe(true);
  await user.click(screen.getByRole('radio', { name: 'Goal별' }));
  expect(changes).toEqual(['graph', 'status']);
  rerender(<Segments label="보기" items={items} isDisabled onChange={value => changes.push(value)} />);
  await user.click(graph);
  expect(changes).toEqual(['graph', 'status']);
});
