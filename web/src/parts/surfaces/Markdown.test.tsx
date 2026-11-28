import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { t } from '../../app/language';
import { Markdown } from './Markdown';
import { markdownCells } from './markdown-blocks';
import { markdownPlace } from './markdown-place';

it.each([
  ['heading', '# 제목\r\n\r\n본문 **굵게** `코드`', 'heading', '제목'],
  ['blockquote', '> ## 인용\n> 글', 'heading', '인용'],
  ['unordered list', '- 첫째\n  - 자식\n- 둘째', 'list', undefined],
  ['ordered list', '1. 첫째\n2. 둘째', 'list', undefined],
])('renders Markdown blocks: %s', (_label, text, role, name) => {
  render(<Markdown text={text} />);
  expect(screen.getAllByRole(role, name ? { name } : {}).length).toBeGreaterThan(0);
});
it('keeps raw HTML inert, renders task lists and fenced code as original text', () => {
  const { container } = render(<Markdown text={'<img src=x onerror=alert(1)>\n\n- [x] 완료\n- [ ] 대기\n\n```js\n<script>위험</script>\n```'} />);
  expect(container.querySelector('img, script')).toBeNull();
  expect(screen.getAllByRole('checkbox').map(node => (node as HTMLInputElement).checked)).toEqual([true, false]);
  expect(screen.getAllByRole('checkbox').every(node => (node as HTMLInputElement).disabled)).toBe(true);
  expect(container.querySelector('pre')?.textContent).toBe('<script>위험</script>');
});
it.each([
  ['https://example.invalid/a?x=1&y=2', true], ['/tasks?view=status', true], ['#target', true],
  ['javascript:alert', false], ['//example.invalid', false], ['\\example.invalid', false],
  ['\u0001javascript:alert', false], ['java\tscript:alert', false], ['data:text/html,danger', false],
])('only emits safe destinations: %s', (url, safe) => {
  render(<Markdown text={`[**표시**](${url})`} />);
  expect(!!screen.queryByRole('link')).toBe(safe);
  expect(screen.getByText('표시')).toBeTruthy();
  if (safe) expect(screen.getByRole('link').getAttribute('href')).toBe(url);
});
it('does not autolink inside an explicit link label or code, and preserves external link destination', () => {
  render(<Markdown text={'[**theora://tasks**](https://example.invalid) `theora://tasks` theora://tasks.'} project="A" />);
  const links = screen.getAllByRole('link');
  expect(links).toHaveLength(2);
  expect(links[0].getAttribute('href')).toBe('https://example.invalid');
  expect(links[0].querySelector('a')).toBeNull();
  expect(links[0].getAttribute('target')).toBe('_blank');
  expect(links[0].getAttribute('rel')).toContain('noopener');
  expect(links[1].getAttribute('href')).toBe('/tasks?project=A');
});
const context = { project: 'A', projects: [{ id: 'A', name: '본체', current: true }, { id: 'B', name: 'Other' }] };
it.each([
  ['theora://tasks', '/tasks?project=A'], ['theora://done?project=other', '/done?project=B'],
  ['theora://task/G-1/T-2?project=Other&run=12', '/task/G-1/T-2?source=B&run=12'],
  ['theora://design/123', '/design/123?source=A'], ['theora://goal/G-1', '/projects'],
  ['theora://settings/theme', '/settings/theme'], ['theora://compare', '/compare?project=A'],
  ['theora://compare?project=Other', '/compare?project=B'], ['theora://compare/report/G-3', '/compare/report/G-3?project=A'],
  ['theora://compare/report/G-3?project=Other', '/compare/report/G-3?project=B'],
  ['theora://compare/report/G-3?project=missing', undefined], ['theora://compare/report/G-3?run=1', undefined],
  ['theora://task/goal/task', undefined], ['theora://goal/goal', undefined], ['theora://compare/report/r-1', undefined],
  ['theora://tasks?run=1', undefined], ['theora://task/G-1/T-2?run=0', undefined],
  ['theora://tasks?project=missing', undefined], ['theora://tasks?project=Other&project=Other', undefined],
  ['theora://tasks?project=%xx', undefined], ['theora://unknown', undefined], ['theora://settings/unknown', undefined],
])('resolves local place %s with the original project/run constraints', (url, href) => {
  expect(markdownPlace(url, context)?.href).toBe(href);
});
it('preserves owning and explicit project scope on comparison links when currentProject differs', () => {
  const foreign = { project: 'B', projects: context.projects };
  expect(markdownPlace('theora://compare', foreign)).toMatchObject({ href: '/compare?project=B', name: t('비교'), source: 'B' });
  expect(markdownPlace('theora://compare/report/G-3', foreign)).toMatchObject({ href: '/compare/report/G-3?project=B', name: t('비교 {0}', 'G-3'), source: 'B' });
  expect(markdownPlace('theora://compare/report/G-3?project=Other', context)).toMatchObject({ href: '/compare/report/G-3?project=B', name: 'Other ' + t('비교 {0}', 'G-3'), source: 'B' });
  expect(markdownPlace('theora://compare?project=Other', context)).toMatchObject({ href: '/compare?project=B', name: 'Other ' + t('비교'), source: 'B' });
});
it('routes a Goal link through its owning screen callback, keeping native fallback when absent', async () => {
  const selections: string[] = [], user = userEvent.setup();
  render(<Markdown text="theora://goal/G-1" {...context} onGoal={(goal, source) => selections.push(source + '/' + goal)} />);
  await user.click(screen.getByRole('link'));
  expect(selections).toEqual(['A/G-1']);
});
it('renders escaped pipes and supports a three-state table sort without turning text into markup', async () => {
  expect(markdownCells('| a\\|b | c |')).toEqual(['a|b', 'c']);
  const user = userEvent.setup();
  render(<Markdown text={'| 이름 | 값 |\n| --- | --- |\n| 둘 | 20 |\n| 하나 | 3 |'} />);
  const table = screen.getByRole('grid'), sort = within(table).getByRole('button', { name: '값' });
  const values = () => within(table).getAllByRole('row').slice(1).map(row => within(row).getByRole('gridcell').textContent);
  expect(values()).toEqual(['20', '3']);
  await user.click(sort); expect(values()).toEqual(['3', '20']);
  await user.click(sort); expect(values()).toEqual(['20', '3']);
  await user.click(sort); expect(values()).toEqual(['20', '3']);
});
it('sandboxes visual fences and accepts resize messages only from their own window', () => {
  const { container, rerender } = render(<Markdown text={'```html\n<h1>그림</h1>\n```'} />);
  const frame = screen.getByTitle('그림') as HTMLIFrameElement;
  expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
  expect(decodeURIComponent(frame.getAttribute('src')!.split('#')[1])).toContain('<h1>그림</h1>');
  expect(container.querySelector('h1')).toBeNull();
  fireEvent(window, new MessageEvent('message', { data: { mdVisualHeight: 500 }, source: window }));
  expect(frame.style.height).toBe('');
  fireEvent(window, new MessageEvent('message', { data: { mdVisualHeight: 123 }, source: frame.contentWindow }));
  expect(frame.style.height).toBe('123px');
  rerender(<Markdown text={'```svg\n' + 'x'.repeat(200001) + '\n```'} />);
  expect(screen.queryByTitle('그림')).toBeNull();
  expect(container.querySelector('pre')?.textContent?.length).toBe(200001);
});

it.each([
  ['paragraph', '[유지](#keep)', '앞 문단\n\n링크 앞 글 [유지](#keep)'],
  ['strong', '**[유지](#keep)**', '**새 글 [유지](#keep)**'],
  ['heading', '# [유지](#keep)', '앞 문단\n\n# [유지](#keep)'],
  ['list item', '- [유지](#keep)\n- 끝', '- 앞 항목\n- [유지](#keep)\n- 끝'],
  ['nested list item', '- 부모\n  - [유지](#keep)', '- 새 부모\n- 부모\n  - 새 자식\n  - [유지](#keep)'],
  ['sibling link', '[유지](#keep) 뒤', '[앞 링크](#new)와 글 [유지](#keep) 뒤'],
])('preserves the surviving link and focus through inserted content: %s', async (_label, before, after) => {
  const user = userEvent.setup();
  const { rerender } = render(<Markdown text={before} project="A" scope="draft" />);
  const link = screen.getByRole('link', { name: '유지' });
  await user.click(link);
  expect(document.activeElement).toBe(link);
  rerender(<Markdown text={after} project="A" scope="draft" />);
  expect(screen.getByRole('link', { name: '유지' })).toBe(link);
  expect(link.isConnected).toBe(true);
  expect(document.activeElement).toBe(link);
});
