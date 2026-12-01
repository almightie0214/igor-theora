import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { readFixture } from '../workspace/test-harness';
import { useWorkCalls } from './WorkEvents';
import { Progress } from './Progress';
import type { LogEvent } from '../../data';
import { ChatToolCalls } from '@astryxdesign/core/Chat';

function WorkEvents({ events, project, active }: { events: readonly LogEvent[]; project: string; active: boolean }) {
  const { calls } = useWorkCalls([{ run: 1, events }], project, active);
  return <ChatToolCalls calls={calls} defaultIsExpanded />;
}

beforeEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
});
afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('reads full event content only on visible expansion, keeps failures readable and cancels hidden reads', async () => {
  const f = readFixture(), user = userEvent.setup();
  const events = [{ seq: 9, kind: 'tool_call', label: 'read_file', text: 'summary', more: true }];
  const view = (active: boolean) => <WorkEvents events={events} project="B" active={active} />;
  const mounted = render(view(true), { wrapper: f.Wrapper }); expect(f.requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: /read_file/ }));
  await waitFor(() => expect(f.requests.calls).toHaveLength(1));
  expect(f.requests.calls[0].path).toBe('/api/design/log?event=9&project=B');
  await act(async () => f.requests.calls[0].reply({ error: 'body unavailable' }, 500));
  expect(screen.getByRole('alert').textContent).toBe('body unavailable');
  await user.click(screen.getByRole('button', { name: /read_file/ })); await user.click(screen.getByRole('button', { name: /read_file/ }));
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
  const tool = screen.getByText('tool between'), second = screen.getByText('second');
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
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=8&after=3&project=B');
  act(() => f.store.log({ project: 'B', design: true, after: 4,
    runs: [{ run: 8, open: false, events: [commentary(2, 'append', ' explanation')] }] }));
  await act(async () => f.requests.calls[1].reply([{ run: 8, open: false, events }]));
  expect(screen.getAllByText('stored explanation')).toHaveLength(1);
});
it('shows exact usage values and unavailable reasons on work events separate from Markdown body', async () => {
  const f = readFixture(), user = userEvent.setup();
  const availableTitle = '입력 26,000 · 캐시 읽기 18,000 · 출력 120';
  const unavailableTitle = '입력 26,000 · 캐시 읽기 0 (미제공) · 직전 입력 8,700 · 히트 — · 재사용 — · 히트: 수치 미제공';
  const events: LogEvent[] = [
    { seq: 24, kind: 'model_response', label: '모델', message: 'measured', more: true,
      usage: '입력 26k · 히트 69.2% · 출력 120', usage_title: availableTitle },
    { seq: 25, kind: 'model_response', label: '모델', message: 'chat answer', more: true,
      usage: '입력 26k · 히트 — · 재사용 —', usage_title: unavailableTitle },
    { seq: 26, kind: 'model_response', label: '모델', text: 'missing metrics', usage: '—', usage_title: '제공 여부 미확인' },
    { seq: 27, kind: 'note', label: 'note', text: 'plain note' },
  ];
  render(<WorkEvents events={events} project="B" active />, { wrapper: f.Wrapper });
  const measuredSummary = screen.getByText('입력 26k · 히트 69.2% · 출력 120');
  expect(measuredSummary.getAttribute('title')).toBe(availableTitle);
  expect(screen.queryByText(availableTitle)).toBeNull();
  await user.click(measuredSummary);
  await waitFor(() => expect(f.requests.calls).toHaveLength(1));
  await act(async () => f.requests.calls[0].reply({ text: '**measured body**', format: 'markdown' }));
  expect(screen.getByText('measured body', { selector: 'strong' })).toBeTruthy();
  const measuredNote = screen.getByText(availableTitle);
  expect(measuredNote.closest('[data-user]')).toBeNull();

  const unavailableSummary = screen.getByText('입력 26k · 히트 — · 재사용 —');
  expect(unavailableSummary.getAttribute('title')).toBe(unavailableTitle);
  await user.click(unavailableSummary);
  await waitFor(() => expect(f.requests.calls).toHaveLength(2));
  await act(async () => f.requests.calls[1].reply({ text: '**chat answer**', format: 'markdown' }));
  expect(screen.getByText('chat answer', { selector: 'strong' })).toBeTruthy();
  const unavailableNote = screen.getByText(unavailableTitle);
  expect(unavailableNote.closest('[data-user]')).toBeNull();
  // Toggling closed and open keeps exactly one usage detail without duplicating it.
  await user.click(unavailableSummary);
  expect(screen.queryByText(unavailableTitle)).toBeNull();
  await user.click(unavailableSummary);
  expect(screen.getAllByText(unavailableTitle)).toHaveLength(1);
  // An event without usage values still displays its unavailable reason on expansion.
  await user.click(screen.getByText('—'));
  expect(screen.getByText('제공 여부 미확인').closest('[data-user]')).toBeNull();
});

it('resolves project and Goal links inside markdown work event bodies using shell link context', async () => {
  history.replaceState({}, '', '/design/1?project=A&source=B');
  const f = readFixture(), user = userEvent.setup();
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const events: LogEvent[] = [{ seq: 30, kind: 'model_response', label: '모델', message: 'links', more: true }];
  const { container } = render(<WorkEvents events={events} project="B" active />, { wrapper: f.Wrapper });
  // The model row shows no words of its own; they are read as said lines or thinking rows.
  expect(screen.queryByText('links')).toBeNull();
  await user.click(screen.getByText('모델'));
  await waitFor(() => expect(f.requests.calls).toHaveLength(1));
  await act(async () => f.requests.calls[0].reply({
    text: 'theora://design/2?project=Alpha theora://goal/G-7 참고 ![작업 도표](/work-diagram.png)\n\n| 열 | 값 |\n| --- | --- |\n| 하나 | 둘 |',
    format: 'markdown',
  }));
  expect(container.querySelector('.surface-markdown')).toBeNull();
  expect(container.querySelector('.surface-markdown-table')).toBeNull();
  expect(container.querySelector('img')).toBeNull();
  expect(screen.getByRole('link', { name: '작업 도표' }).getAttribute('href')).toBe('/work-diagram.png');
  expect(f.requests.calls).toHaveLength(1);
  expect(screen.getByRole('table')).toBeTruthy();
  expect(screen.getByRole('link', { name: 'Alpha 대화 2' }).getAttribute('href')).toBe('/design/2?source=A');
  await user.click(screen.getByRole('link', { name: 'Goal G-7' }));
  expect(location.pathname).toBe('/goal/G-7');
  expect(new URLSearchParams(location.search).get('source')).toBe('B');
});
