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
  const prefixed = '새 설명\n\n' + source;
  rerender(view(prefixed));
  expect(region.scrollLeft).toBe(42);
  rerender(view(null)); rerender(view(prefixed));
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

it.each([
  ['a preceding paragraph', '설명 문단\n\n' + source],
  ['a preceding row', source.replace('| [둘]', '| 앞 | 1 |\n| [둘]')],
  ['text before a surviving cell link', source.replace('[둘]', '새 글 [둘]')],
  ['a column reorder', '| 값 | 이름 |\n| --- | --- |\n| **20** | [둘](#two) |\n| `-3.5` | [하나](#one) |\n| 2e2 | 셋 |'],
  ['another table with the same headings and a preceding row',
    '| 이름 | 값 |\n| --- | --- |\n| 다른 표 | 0 |\n\n' + source.replace('| [둘]', '| 앞 | 1 |\n| [둘]')],
])('keeps the table link and reading position after inserting %s', async (_change, after) => {
  const user = userEvent.setup();
  const { rerender } = render(<Markdown text={source} project="A" scope="draft" />);
  const link = screen.getByRole('link', { name: '둘' });
  await user.click(link);
  const active = document.activeElement, region = screen.getByRole('region');
  expect(region.contains(active)).toBe(true);
  region.scrollLeft = 42; fireEvent.scroll(region);
  rerender(<Markdown text={after} project="A" scope="draft" />);
  expect(screen.getByRole('link', { name: '둘' })).toBe(link);
  expect(link.isConnected).toBe(true);
  expect(document.activeElement).toBe(active);
  expect(link.closest('.surface-markdown-table')).toBe(region);
  expect(region.scrollLeft).toBe(42);
});

it.each(['', '새 설명\n\n'])('restores independent table state on scope round trips with prefix %s', async prefix => {
  const user = userEvent.setup();
  const view = (scope: string, text = source) => <MarkdownProvider project="A"><Markdown project="A" scope={scope} text={text} /></MarkdownProvider>;
  const { rerender } = render(view('first'));
  await beginResize(user); await user.keyboard('{ArrowRight}{Enter}');
  const width = rangeValue();
  await user.click(screen.getByRole('button', { name: '값' }));
  // A scope switch can commit before the browser delivers its coalesced scroll event.
  const first = screen.getByRole('region'); first.scrollLeft = 42;
  rerender(view('second'));
  expect(values()).toEqual(['20', '-3.5', '2e2']);
  expect(screen.getByRole('region').scrollLeft).toBe(0);
  await user.click(screen.getByRole('button', { name: '값' }));
  await user.click(screen.getByRole('button', { name: '값' }));
  const second = screen.getByRole('region'); second.scrollLeft = 17;
  rerender(view('first', prefix + source));
  expect(values()).toEqual(['-3.5', '20', '2e2']);
  await waitFor(() => expect(screen.getByRole('region').scrollLeft).toBe(42));
  expect(rangeValue()).toBe(width);
  rerender(view('second'));
  expect(values()).toEqual(['2e2', '20', '-3.5']);
  await waitFor(() => expect(screen.getByRole('region').scrollLeft).toBe(17));
});

it.each(['값', '합계 값', '값 "인용"'])('restores edited column %s and widths on reopen and resets only sorting on project change', async label => {
  const before = `| 이름 | ${label} | 설명 |\n| --- | --- | --- |\n| a | 20 | 내용 |\n| z | 3 | 내용 |`;
  const edited = `| ${label} | 이름 | 설명 |\n| --- | --- | --- |\n| 20 | a | 내용 |\n| 3 | z | 내용 |`;
  const view = (text: string | null, project = 'A') => <MarkdownProvider project={project}>
    {text !== null && <Markdown text={text} project={project} scope="edited" />}
  </MarkdownProvider>;
  const user = userEvent.setup(), { rerender } = render(view(before));
  rerender(view(edited));
  const valueHead = screen.getAllByRole('columnheader')[0];
  await user.click(within(valueHead).getByRole('button', { name: /열 너비/ }));
  const valueSlider = within(valueHead).getByRole('slider', { name: name => name.includes(label) }) as HTMLInputElement;
  await waitFor(() => expect(document.activeElement).toBe(valueSlider));
  const originalWidth = Number(valueSlider.value);
  await user.keyboard('{ArrowRight}{ArrowRight}{Enter}');
  const width = valueSlider.value;
  expect(Number(width)).toBeGreaterThan(originalWidth);
  await user.click(within(valueHead).getByRole('button', { name: label }));
  const orderedValues = () => screen.getAllByRole('rowheader').map(cell => cell.textContent);
  expect(orderedValues()).toEqual(['3', '20']);
  const region = screen.getByRole('region'); region.scrollLeft = 55; fireEvent.scroll(region);
  rerender(view(null)); rerender(view(edited));
  const head = screen.getAllByRole('columnheader')[0];
  expect(head.getAttribute('aria-sort')).toBe('ascending');
  expect(screen.getAllByRole('columnheader')[1].getAttribute('aria-sort')).toBe('none');
  expect(orderedValues()).toEqual(['3', '20']);
  expect((within(head).getByRole('slider') as HTMLInputElement).value).toBe(width);
  await waitFor(() => expect(screen.getByRole('region').scrollLeft).toBe(55));
  rerender(view(edited, 'B'));
  expect(orderedValues()).toEqual(['20', '3']);
  expect(screen.getAllByRole('columnheader').every(column => column.getAttribute('aria-sort') === 'none')).toBe(true);
  expect((within(screen.getAllByRole('columnheader')[0]).getByRole('slider') as HTMLInputElement).value).toBe(width);
  rerender(view(edited, 'A'));
  expect(orderedValues()).toEqual(['20', '3']);
  await waitFor(() => expect(screen.getByRole('region').scrollLeft).toBe(55));
});
