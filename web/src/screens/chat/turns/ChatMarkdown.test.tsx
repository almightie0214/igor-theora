import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { MarkdownLinksContext } from '../../../parts/surfaces';
import { ChatMarkdown } from './ChatMarkdown';

const linkContext = {
  project: 'A',
  projects: [
    { id: 'A', name: '본체', current: true },
    { id: 'B', name: 'Other' },
  ],
};

it('calls onGoal with goal id and source for bare and explicit theora://goal links via MarkdownLinksContext', async () => {
  const user = userEvent.setup();
  const opened: string[] = [];
  render(
    <MarkdownLinksContext value={{
      projects: linkContext.projects,
      onGoal: (goal, source) => opened.push(`${source}/${goal}`),
    }}>
      <ChatMarkdown
        project="A"
        text={'참고: theora://goal/G-1 그리고 [다른 Goal](theora://goal/G-9?project=Other)'}
      />
    </MarkdownLinksContext>,
  );

  const bare = screen.getByRole('link', { name: 'Goal G-1' });
  expect(bare.getAttribute('href')).toBe('/projects');
  expect(bare.getAttribute('data-design-goal')).toBe('G-1');
  expect(bare.getAttribute('data-source')).toBe('A');
  await user.click(bare);

  const explicit = screen.getByRole('link', { name: '다른 Goal' });
  expect(explicit.getAttribute('data-design-goal')).toBe('G-9');
  expect(explicit.getAttribute('data-source')).toBe('B');
  await user.click(explicit);

  expect(opened).toEqual(['A/G-1', 'B/G-9']);
});

it.each([
  ['https://example.invalid/a?x=1&y=2', true, true],
  ['/tasks?view=status', true, false],
  ['#target', true, false],
  ['javascript:alert(1)', false, false],
  ['vbscript:msgbox(1)', false, false],
  ['data:text/html,<script>alert(1)</script>', false, false],
  ['//example.invalid', false, false],
  ['\\example.invalid', false, false],
  ['\u0001javascript:alert(1)', false, false],
  ['java\tscript:alert(1)', false, false],
  ['ftp://example.invalid/file', false, false],
])('enforces safe link destinations for %s', (url, safe, external) => {
  const { container } = render(<ChatMarkdown text={`[**표시**](${url})`} />);
  const links = container.querySelectorAll('a');
  expect(links).toHaveLength(safe ? 1 : 0);
  expect(container.textContent).toContain('표시');
  if (safe) {
    expect(links[0].getAttribute('href')).toBe(url);
    expect(links[0].getAttribute('target')).toBe(external ? '_blank' : null);
    expect(links[0].getAttribute('rel')).toBe('noopener noreferrer');
  }
});

it('does not autolink inside explicit link labels or inline code, trims trailing punctuation, and leaves unknown theora:// as text', () => {
  render(
    <ChatMarkdown
      text={'[**theora://tasks**](https://example.invalid) `theora://tasks` theora://tasks. theora://unknown'}
      {...linkContext}
    />,
  );
  const links = screen.getAllByRole('link');
  expect(links).toHaveLength(2);
  expect(links[0].getAttribute('href')).toBe('https://example.invalid');
  expect(links[0].querySelector('a')).toBeNull();
  expect(links[0].getAttribute('target')).toBe('_blank');
  expect(links[1].getAttribute('href')).toBe('/tasks?project=A');
  expect(links[1].textContent).toBe('Task 보드');
  expect(screen.getByText(/theora:\/\/unknown/)).toBeTruthy();
});

it('renders Astryx tables without sorting or column resizers, sandboxes svg/html fences, and keeps raw HTML inert', () => {
  const text = [
    '<img src=x onerror=alert(1)>',
    '',
    '| 경우 | 지금 | 바꾼 뒤 |',
    '| --- | --- | --- |',
    '| 파일 1개 | 6분 | 25초 |',
    '',
    '```ts',
    'const value = 1;',
    '```',
    '',
    '```svg',
    '<svg width="40" height="20"><rect width="40" height="20"/></svg>',
    '```',
    '',
    '```html',
    '<p>그림</p>',
    '```',
  ].join('\n');
  const { container } = render(<ChatMarkdown text={text} />);

  expect(container.querySelector('img, script')).toBeNull();
  expect(container.querySelector('.surface-markdown')).toBeNull();
  expect(container.querySelector('.surface-markdown-table')).toBeNull();
  expect(container.querySelector('.surface-markdown-resizer')).toBeNull();

  const table = screen.getByRole('table');
  expect(within(table).queryAllByRole('button')).toHaveLength(0);
  expect(within(table).getByText('6분')).toBeTruthy();

  const code = container.querySelector('pre.chat-markdown-code > code');
  expect(code?.textContent).toBe('const value = 1;');

  const frames = screen.getAllByTitle('그림') as HTMLIFrameElement[];
  expect(frames).toHaveLength(2);
  expect(frames.every(frame => frame.getAttribute('sandbox') === 'allow-scripts')).toBe(true);
  fireEvent(window, new MessageEvent('message', { data: { mdVisualHeight: 84 }, source: frames[0].contentWindow }));
  expect(frames[0].style.height).toBe('84px');
});

it('renders inline and standalone Markdown images through the safe link contract without creating img tags', async () => {
  const user = userEvent.setup();
  const opened: string[] = [];
  const text = [
    '참고 ![내부 도표](/diagram.png) 그리고 [![중첩 도표](/nested.png)](https://example.invalid/page)',
    '',
    '![외부 도표](https://example.invalid/chart.png)',
    '',
    '![목표 그림](theora://goal/G-1)',
    '',
    '![위험1](javascript:alert(1)) ![위험2](data:image/svg+xml,<svg/>) ![위험3](//example.invalid/evil.png)',
  ].join('\n');
  const { container } = render(
    <ChatMarkdown
      text={text}
      {...linkContext}
      onGoal={(goal, source) => opened.push(`${source}/${goal}`)}
    />,
  );

  expect(container.querySelectorAll('img')).toHaveLength(0);

  const internal = screen.getByRole('link', { name: '내부 도표' });
  expect(internal.getAttribute('href')).toBe('/diagram.png');
  expect(internal.getAttribute('target')).toBeNull();
  expect(internal.getAttribute('rel')).toBe('noopener noreferrer');

  const nested = screen.getByRole('link', { name: '중첩 도표' });
  expect(nested.getAttribute('href')).toBe('https://example.invalid/page');
  expect(nested.querySelector('a')).toBeNull();

  const external = screen.getByRole('link', { name: '외부 도표' });
  expect(external.getAttribute('href')).toBe('https://example.invalid/chart.png');
  expect(external.getAttribute('target')).toBe('_blank');
  expect(external.getAttribute('rel')).toBe('noopener noreferrer');

  await user.click(screen.getByRole('link', { name: '목표 그림' }));
  expect(opened).toEqual(['A/G-1']);

  for (const unsafe of ['위험1', '위험2', '위험3']) {
    expect(screen.queryByRole('link', { name: unsafe })).toBeNull();
    expect(container.textContent).toContain(unsafe);
  }
});

it('keeps link DOM identity and focus stable across parent rerenders', async () => {
  const user = userEvent.setup();
  const onGoal = () => {};
  const { rerender } = render(<ChatMarkdown text="theora://goal/G-1" {...linkContext} onGoal={onGoal} />);
  const link = screen.getByRole('link', { name: 'Goal G-1' });
  await user.click(link);
  link.focus();
  expect(document.activeElement).toBe(link);

  rerender(<ChatMarkdown text="theora://goal/G-1" {...linkContext} onGoal={() => {}} />);
  expect(screen.getByRole('link', { name: 'Goal G-1' })).toBe(link);
  expect(document.activeElement).toBe(link);
});
