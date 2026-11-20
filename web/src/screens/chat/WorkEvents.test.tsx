import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readFixture } from '../workspace/test-harness';
import { WorkEvents } from './WorkEvents';
import { Progress } from './Progress';
import type { LogEvent } from '../../data';

it('reads full event content only on visible expansion, keeps failures readable and cancels hidden reads', async () => {
  const f = readFixture(), user = userEvent.setup();
  const events = [{ seq: 9, kind: 'tool_call', label: 'read_file', text: 'summary', more: true }];
  const view = (active: boolean) => <WorkEvents events={events} project="B" active={active} />;
  const mounted = render(view(true), { wrapper: f.Wrapper }); expect(f.requests.calls).toHaveLength(0);
  await user.click(screen.getByText('read_file · summary'));
  await waitFor(() => expect(f.requests.calls).toHaveLength(1));
  expect(f.requests.calls[0].path).toBe('/api/log/theora-designer/designer?event=9&project=B');
  await act(async () => f.requests.calls[0].reply({ error: 'body unavailable' }, 500));
  expect(screen.getByRole('alert').textContent).toBe('body unavailable');
  await user.click(screen.getByText('read_file · summary')); await user.click(screen.getByText('read_file · summary'));
  await waitFor(() => expect(f.requests.calls).toHaveLength(2));
  mounted.rerender(view(false)); expect(f.requests.calls[1].init.signal?.aborted).toBe(true);
  await act(async () => f.requests.calls[1].reply({ text: 'late hidden body' }));
  expect(screen.queryByText('late hidden body')).toBeNull();
  mounted.rerender(view(true)); await waitFor(() => expect(f.requests.calls).toHaveLength(3));
  await act(async () => f.requests.calls[2].reply({ text: 'full content\nsecond line' }));
  expect(screen.getByText('full content second line', { selector: 'pre' })).toBeTruthy();
});
const commentary = (seq: number, op: string, text = '', request = 1, attempt = 1, item = 0): LogEvent =>
  ({ seq, kind: 'note', design_stream: 'commentary', request, attempt, item, op, text });
it('folds stored commentary identities in tool order, deduplicates seqs and handles end/reset/truncated without exposing reply previews', () => {
  const f = readFixture();
  const events: LogEvent[] = [commentary(1, 'begin', 'first'), { seq: 2, kind: 'tool_call', label: 'search', text: 'tool between' },
    commentary(3, 'append', ' continued'), commentary(4, 'end'), commentary(5, 'begin', 'second', 2),
    commentary(6, 'begin', 'other attempt', 2, 2), commentary(7, 'begin', '<script>literal</script>', 2, 2, 1),
    { seq: 8, kind: 'note', design_stream: true, text: 'reply must stay out' }];
  const view = (events: readonly LogEvent[]) => <WorkEvents events={events} project="B" active />;
  const mounted = render(view(events), { wrapper: f.Wrapper });
  const first = screen.getByText('first continued');
  const tool = screen.getByText('search · tool between'), second = screen.getByText('second');
  expect(first.compareDocumentPosition(tool) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(tool.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getByText('other attempt')).toBeTruthy(); expect(screen.getByText('<script>literal</script>')).toBeTruthy();
  expect(screen.queryByText('reply must stay out')).toBeNull(); expect(mounted.container.querySelector('script')).toBeNull();
  mounted.rerender(view([...events, commentary(3, 'append', ' continued'), commentary(9, 'truncated')]));
  expect(screen.getByText('first continued')).toBe(first); expect(screen.getAllByText('first continued')).toHaveLength(1);
  expect(screen.getByText('미리보기 한도 도달')).toBeTruthy();
  mounted.rerender(view([...events, commentary(9, 'reset'), commentary(10, 'begin', 'replacement')]));
  expect(screen.queryByText('first continued')).toBeNull();
  expect(second.compareDocumentPosition(screen.getByText('replacement')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(f.requests.calls).toHaveLength(0);
});
it('reads commentary from a finished runs stored log after reopening and reconnects without duplicate appended text', async () => {
  const f = readFixture(); f.seed('B'); const user = userEvent.setup();
  const view = () => <Progress turn={{ id: 70, run_id: 8, delivery: 'done', answer: 'saved' }} project="B" active />;
  const mounted = render(view(), { wrapper: f.Wrapper });
  await user.click(screen.getByRole('button', { name: /동안 작업/ }));
  const events = [commentary(1, 'begin', 'stored'), commentary(2, 'append', ' explanation'), commentary(3, 'end')];
  await act(async () => f.requests.calls[0].reply([{ run: 8, open: false, events }]));
  expect(screen.getByText('stored explanation')).toBeTruthy();
  mounted.unmount(); render(view(), { wrapper: f.Wrapper });
  await user.click(screen.getByRole('button', { name: /동안 작업/ }));
  expect(f.requests.calls[1].path).toContain('after=3&run=8&project=B');
  act(() => f.store.log({ project: 'B', goal: 'theora-designer', task: 'designer', after: 4,
    runs: [{ run: 8, open: false, events: [commentary(2, 'append', ' explanation')] }] }));
  await act(async () => f.requests.calls[1].reply([{ run: 8, open: false, events }]));
  expect(screen.getAllByText('stored explanation')).toHaveLength(1);
});
