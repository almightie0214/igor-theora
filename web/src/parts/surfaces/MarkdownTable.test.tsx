import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Markdown } from './Markdown';
import { MarkdownProvider } from './markdown-memory';

const source = '| 이름 | 값 |\n| --- | --- |\n| [둘](#two) | **20** |\n| [하나](#one) | `-3.5` |\n| 셋 | 2e2 |';
const values = () => screen.getAllByRole('row').slice(1).map(row => within(row).getByRole('gridcell').textContent);
const rangeValue = () => Number((screen.getByRole('slider') as HTMLInputElement).value);
async function beginResize(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: /열 너비/ }));
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('slider')));
}

it('sorts numeric display values rather than Markdown syntax and restores the original row order', async () => {
  const user = userEvent.setup();
  render(<Markdown text={source} />);
  await user.click(screen.getByRole('button', { name: '값' }));
  expect(values()).toEqual(['-3.5', '20', '2e2']);
  await user.click(screen.getByRole('button', { name: '값' }));
  expect(values()).toEqual(['2e2', '20', '-3.5']);
  await user.click(screen.getByRole('button', { name: '값' }));
  expect(values()).toEqual(['20', '-3.5', '2e2']);
});
it('resizes independently with keyboard, commits with Enter and rolls back with Escape', async () => {
  const user = userEvent.setup();
  render(<Markdown text={source} />);
  const original = rangeValue();
  await beginResize(user);
  await user.keyboard('{ArrowRight}{ArrowRight}{Enter}');
  const saved = rangeValue(); expect(saved).toBeGreaterThan(original);
  expect(values()).toEqual(['20', '-3.5', '2e2']);
  await beginResize(user);
  await user.keyboard('{ArrowRight}');
  expect(rangeValue()).toBeGreaterThan(saved);
  await user.keyboard('{Escape}'); expect(rangeValue()).toBe(saved);
  await user.click(screen.getByRole('button', { name: '값' }));
  expect(rangeValue()).toBe(saved);
});
it('resizes by pointer and restores the starting width on pointer cancellation', async () => {
  const user = userEvent.setup();
  render(<Markdown text={source} />);
  const input = screen.getByRole('slider'), handle = input.parentElement!, original = rangeValue();
  await user.pointer([{ target: handle, keys: '[MouseLeft>]', coords: { clientX: 0, clientY: 0, pageX: 0, pageY: 0 } },
    { target: handle, coords: { clientX: 40, clientY: 0, pageX: 40, pageY: 0 } }, { keys: '[/MouseLeft]' }]);
  const saved = rangeValue(); expect(saved).toBeGreaterThan(original);
  await user.pointer([{ target: handle, keys: '[MouseLeft>]', coords: { clientX: 40, clientY: 0, pageX: 40, pageY: 0 } },
    { target: handle, coords: { clientX: 80, clientY: 0, pageX: 80, pageY: 0 } }]);
  expect(rangeValue()).toBeGreaterThan(saved);
  fireEvent.pointerCancel(handle, { pointerId: 1 });
  await user.pointer({ keys: '[/MouseLeft]' });
  expect(rangeValue()).toBe(saved);
  await user.pointer([{ target: handle, keys: '[MouseLeft>]', coords: { pageX: 40, pageY: 0 } },
    { target: handle, coords: { pageX: 80, pageY: 0 } }]);
  expect(rangeValue()).toBeGreaterThan(saved);
  await user.keyboard('{Escape}');
  await user.pointer([{ target: handle, coords: { pageX: 120, pageY: 0 } }, { keys: '[/MouseLeft]' }]);
  expect(rangeValue()).toBe(saved);
});
it('keeps sort, widths, focus and horizontal reading position on update and page revisit, resetting order on project change', async () => {
  const user = userEvent.setup();
  const view = (text: string | null, project = 'A') => <MarkdownProvider project={project}>
    {text !== null && <Markdown text={text} project={project} scope="task/g/t" />}
  </MarkdownProvider>;
  const { rerender } = render(view(source));
  await beginResize(user);
  await user.keyboard('{ArrowRight}{Enter}'); const saved = rangeValue();
  await user.click(screen.getByRole('button', { name: '값' })); expect(values()).toEqual(['-3.5', '20', '2e2']);
  const focus = document.activeElement, region = screen.getByRole('region');
  expect(region.contains(focus)).toBe(true);
  region.scrollLeft = 42; fireEvent.scroll(region);
  rerender(view(source + '\n| 넷 | 40 |'));
  expect(values()).toEqual(['-3.5', '20', '40', '2e2']);
  expect(document.activeElement).toBe(focus); expect(region.scrollLeft).toBe(42); expect(rangeValue()).toBe(saved);
  rerender(view(null)); rerender(view(source));
  expect(values()).toEqual(['-3.5', '20', '2e2']); expect(rangeValue()).toBe(saved);
  await waitFor(() => expect(screen.getByRole('region').scrollLeft).toBe(42));
  rerender(view(source, 'B'));
  expect(values()).toEqual(['20', '-3.5', '2e2']); expect(rangeValue()).toBe(saved);
});
it('does not sort when a Markdown header link is activated', async () => {
  const user = userEvent.setup();
  render(<Markdown text={'| [이름](#head) | 값 |\n| --- | --- |\n| z | 1 |\n| a | 2 |'} />);
  const head = screen.getAllByRole('columnheader')[0];
  await user.click(within(head).getByRole('link'));
  expect(head.getAttribute('aria-sort')).toBe('none');
  expect(values()).toEqual(['1', '2']);
  await user.click(within(head).getByRole('button', { name: '이름' }));
  expect(values()).toEqual(['2', '1']);
});
