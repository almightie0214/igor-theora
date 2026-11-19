import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nProvider } from 'react-aria-components';
import { expect, it, onTestFinished } from 'vitest';
import { TextInput, MultilineInput, NumericInput, DateField } from './Fields';

it('labels the text input, emits edits, associates errors and descriptions, and disables editing', async () => {
  const changes: string[] = [];
  const user = userEvent.setup();
  const props = { label: '이름', onChange: (value: string) => changes.push(value) };
  const { rerender } = render(<TextInput {...props} description="Goal 이름" />);
  const input = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.tab();
  expect(document.activeElement).toBe(input);
  await user.keyboard('Goal');
  expect(input.value).toBe('Goal');
  expect(changes.at(-1)).toBe('Goal');
  const description = screen.getByText('Goal 이름');
  expect(input.getAttribute('aria-describedby')?.split(' ')).toContain(description.id);
  rerender(<TextInput {...props} error="필수 입력" />);
  expect(input.getAttribute('aria-invalid')).toBe('true');
  expect(input.getAttribute('aria-describedby')?.split(' ')).toContain(screen.getByText('필수 입력').id);
  rerender(<TextInput {...props} isDisabled />);
  await user.type(input, 'X');
  expect(input.value).toBe('Goal');
  expect(changes.at(-1)).toBe('Goal');
});

it('preserves multiple lines and composition without treating Enter as a submit', async () => {
  const changes: string[] = [];
  const user = userEvent.setup();
  const { rerender } = render(<MultilineInput label="설명" onChange={value => changes.push(value)} />);
  const input = screen.getByRole('textbox', { name: '설명' }) as HTMLTextAreaElement;
  await user.tab();
  expect(document.activeElement).toBe(input);
  await user.keyboard('first{Enter}second');
  expect(input.value).toBe('first\nsecond');
  fireEvent.compositionStart(input);
  fireEvent.change(input, { target: { value: 'first\n한글' } });
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
  fireEvent.compositionEnd(input);
  expect(changes.at(-1)).toBe('first\n한글');
  rerender(<MultilineInput label="설명" isDisabled />);
  await user.type(input, 'X');
  expect(input.value).toBe('first\n한글');
});

it('edits numbers with keyboard steps, clamps boundaries, and blocks disabled changes', async () => {
  const changes: number[] = [];
  const user = userEvent.setup();
  const props = { label: '동시 실행 수', minValue: 1, maxValue: 3, defaultValue: 2, onChange: (value: number) => changes.push(value) };
  const { rerender } = render(<I18nProvider locale="en-US"><NumericInput {...props} /></I18nProvider>);
  const input = screen.getByRole('textbox', { name: '동시 실행 수' }) as HTMLInputElement;
  await user.tab();
  expect(document.activeElement).toBe(input);
  await user.keyboard('{ArrowUp}{ArrowUp}');
  expect(input.value).toBe('3');
  expect(changes).toEqual([3]);
  await user.keyboard('{ArrowDown}');
  expect(input.value).toBe('2');
  await user.clear(input);
  await user.type(input, '9');
  await user.tab();
  expect(input.value).toBe('3');
  rerender(<I18nProvider locale="en-US"><NumericInput {...props} isDisabled /></I18nProvider>);
  const previous = [...changes];
  await user.click(input);
  await user.keyboard('{ArrowDown}1');
  expect(changes).toEqual(previous);
});

// Browsers do not dispatch selectionchange for an unchanged collapsed range.
// happy-dom 21 dispatches synchronously even for a no-op, recursively invoking React Aria.
function idempotentSelectionCollapse() {
  const selection = document.getSelection()!;
  const collapse = selection.collapse;
  selection.collapse = function (node, offset = 0) {
    if (this.isCollapsed && this.anchorNode === node && this.anchorOffset === offset) return;
    collapse.call(this, node, offset);
  };
  onTestFinished(() => { selection.collapse = collapse; });
}

it('names date segments, accepts date edits and arrow navigation, and disables the field', async () => {
  idempotentSelectionCollapse();
  const changes: string[] = [];
  const user = userEvent.setup();
  const props = { label: '날짜', onChange: (value: { toString(): string } | null) => { if (value) changes.push(value.toString()); } };
  const { rerender } = render(<I18nProvider locale="en-US"><DateField {...props} /></I18nProvider>);
  const month = screen.getByRole('spinbutton', { name: /month/i });
  const day = screen.getByRole('spinbutton', { name: /day/i });
  const year = screen.getByRole('spinbutton', { name: /year/i });
  expect(screen.getByRole('group', { name: '날짜' })).toBeTruthy();
  await user.tab();
  expect(document.activeElement).toBe(month);
  await user.keyboard('11');
  await user.click(day);
  await user.keyboard('18');
  await user.click(year);
  await user.keyboard('2026');
  await user.tab({ shift: true });
  expect(document.activeElement).toBe(day);
  expect(changes.at(-1)).toBe('2026-11-18');
  await user.keyboard('{ArrowUp}');
  expect(changes.at(-1)).toBe('2026-11-19');
  rerender(<I18nProvider locale="en-US"><DateField {...props} isDisabled /></I18nProvider>);
  const previous = [...changes];
  await user.click(day);
  await user.keyboard('{ArrowDown}');
  expect(changes).toEqual(previous);
});
