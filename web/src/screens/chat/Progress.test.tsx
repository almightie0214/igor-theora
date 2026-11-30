import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
beforeEach(() => { applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }); });
import { readFixture } from '../workspace/test-harness';
import { activity, Progress, ProgressClockContext } from './Progress';
import { continuedFrom } from './RunWork';
import { elapsed } from './workRows';

it('formats elapsed work, reports tool activity with concurrent calls and follows continuation chains without cycles', () => {
  const at = '2026-01-01T00:00:00Z', start = Date.parse(at);
  expect([0, 65, 3660].map(seconds => elapsed(at, start + seconds * 1000))).toEqual(['0초', '1분 5초', '1시간 1분']);
  expect(elapsed(undefined)).toBe('—'); expect(elapsed(at, start - 1000)).toBe('0초');
  const calls = [{ seq: 1, kind: 'tool_call', label: 'read_file', text: 'a.txt', call: 'a' },
    { seq: 2, kind: 'tool_call', label: 'search', text: 'find', call: 'b' }];
  expect(activity(calls)).toBe('검색하는 중 · find');
  expect(activity([...calls, { seq: 3, kind: 'tool_result', call: 'b' }])).toBe('파일을 읽는 중 · a.txt');
  expect(activity([...calls, { seq: 3, kind: 'tool_result', call: 'b' }, { seq: 4, kind: 'tool_result', call: 'a' }])).toBe('모델 응답을 기다리는 중');
  expect(activity([{ seq: 5, kind: 'model_request' }])).toBe('모델 응답을 기다리는 중');
  const runs = [{ run: 8, events: [{ seq: 4, kind: 'note', label: 'continued_from', text: '7' }] },
    { run: 7, events: [{ seq: 2, kind: 'note', label: 'continued_from', text: '8' }] }, { run: 9, events: [] }];
  expect(continuedFrom(runs[0], [8])).toBe(7);
  expect(continuedFrom(runs[1], [7, 8])).toBeUndefined();
  for (const text of ['0', '-1', '1.2', 'not a run', '9007199254740992']) {
    expect(continuedFrom({ run: 8, events: [{ seq: 1, kind: 'note', label: 'continued_from', text }] }, [8])).toBeUndefined();
  }
});
it('loads pending work once through the shared log store, isolates runs and sources, retains expansion and fills gaps after visibility return', async () => {
  const f = readFixture(), turn = { id: 70, run_id: 8, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  f.seed('B');
  const view = (active = true) => <Progress turn={turn} project="B" active={active} />;
  const mounted = render(view(), { wrapper: f.Wrapper }), user = userEvent.setup();
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design/log?run=8&after=0&project=B']);
  await act(async () => f.requests.calls[0].reply([
    { run: 7, header: 'Earlier', events: [{ seq: 1, kind: 'tool_call', text: 'earlier work' }] },
    { run: 8, header: 'Current', events: [{ seq: 2, kind: 'note', label: 'continued_from', text: '7' }, { seq: 3, kind: 'tool_call', label: 'search', text: 'current work', call: 'c' }] },
    { run: 9, header: 'Unrelated', events: [{ seq: 4, text: 'unrelated work' }] },
  ]));
  const head = screen.getByRole('button', { name: /생각 중.*검색하는 중 · current work/ });
  await user.click(head); expect(head.getAttribute('aria-expanded')).toBe('true');
  expect(f.requests.calls).toHaveLength(2);
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=7&after=0&project=B');
  await act(async () => f.requests.calls[1].reply([{ run: 7, header: 'Earlier', events: [{ seq: 100, kind: 'note', label: 'continued_from', text: '8' }] }]));
  // Linked runs read so far become one list under the group label '작업 n개'.
  const group = screen.getByRole('button', { name: /^작업 3개 · / });
  expect(group.getAttribute('aria-expanded')).toBe('true');
  expect(screen.getByText('current work')).toBeTruthy(); expect(screen.queryByText('unrelated work')).toBeNull();
  expect(f.requests.calls).toHaveLength(2);
  act(() => f.store.log({ project: 'A', design: true, after: 20, runs: [{ run: 8, events: [{ seq: 20, text: 'foreign work' }] }] }));
  act(() => f.store.log({ project: 'B', goal: 'theora-designer', task: 'designer', after: 21, runs: [{ run: 8, events: [{ seq: 21, text: 'legacy reserved work' }] }] }));
  expect(screen.queryByText(/foreign work/)).toBeNull();
  expect(screen.queryByText(/legacy reserved work/)).toBeNull();
  mounted.rerender(view(false)); expect(f.requests.calls).toHaveLength(2);
  mounted.rerender(view());
  await waitFor(() => expect(f.requests.calls).toHaveLength(4));
  expect(f.requests.calls.slice(2).map(call => call.path).sort()).toEqual([
    '/api/design/log?run=7&after=100&project=B', '/api/design/log?run=8&after=3&project=B',
  ]);
  expect(group.getAttribute('aria-expanded')).toBe('true');
  await act(async () => f.requests.calls.slice(2).forEach(call => call.reply([{ run: 8, events: [{ seq: 5, kind: 'tool_result', call: 'c', text: 'gap result' }] }])));
  expect(group.textContent).toContain('작업 4개');
  expect(group.textContent).toContain('모델 응답을 기다리는 중');
  expect(screen.getByText('gap result')).toBeTruthy();
});
it('does not fetch finished/folded or queued work; shows stopped and failed states and errors on an opened read', async () => {
  const f = readFixture();
  f.seed('B', { engine: { state: 'stopped' } });
  const mounted = render(<><Progress turn={{ id: 1, delivery: 'ready' }} project="B" active />
    <Progress turn={{ id: 2, run_id: 8, delivery: 'done', answer: 'done' }} project="B" active /></>, { wrapper: f.Wrapper });
  expect(screen.getByRole('status').textContent).toContain('엔진이 꺼져 있습니다'); expect(f.requests.calls).toHaveLength(0);
  mounted.rerender(<Progress turn={{ id: 2, run_id: 8, error: 'failed' }} project="B" active />);
  await userEvent.setup().click(screen.getByRole('button', { name: '작업 기록' }));
  expect(f.requests.calls).toHaveLength(1);
  await act(async () => f.requests.calls[0].reply({ error: 'log unavailable' }, 500));
  expect(screen.getByRole('alert').textContent).toContain('log unavailable');
  await userEvent.setup().click(screen.getByRole('button', { name: '다시 시도' }));
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=8&after=0&project=B');
  await act(async () => f.requests.calls[1].reply([{ run: 8, events: [] }]));
  expect(screen.queryByRole('alert')).toBeNull();
});
it('stops progress clocks when the pane/document is hidden and resumes only visible pending work', () => {
  const f = readFixture(), callbacks = new Set<() => void>();
  let now = Date.parse('2026-01-01T00:00:00Z');
  const clock = { now: () => now, start(tick: () => void) { callbacks.add(tick); return () => { callbacks.delete(tick); }; } };
  const view = (active: boolean) => <ProgressClockContext value={clock}><Progress turn={{ id: 1, delivery: 'ready', created_at: '2026-01-01T00:00:00Z' }} project="B" active={active} /></ProgressClockContext>;
  const mounted = render(view(true), { wrapper: f.Wrapper });
  expect(callbacks.size).toBe(1); expect(screen.getByRole('status').textContent).toContain('0초');
  act(() => { now += 5000; callbacks.forEach(tick => tick()); }); expect(screen.getByRole('status').textContent).toContain('5초');
  mounted.rerender(view(false)); expect(callbacks.size).toBe(0);
  mounted.rerender(view(true)); expect(callbacks.size).toBe(1);
  act(() => f.store.setVisible(false)); expect(callbacks.size).toBe(0);
  act(() => f.store.setVisible(true)); expect(callbacks.size).toBe(1);
  mounted.unmount(); expect(callbacks.size).toBe(0);
});
it('changes selected run subscriptions and fences late old reads instead of merging them into the new turn', async () => {
  const f = readFixture(); f.seed('B');
  const view = (run: number) => <Progress turn={{ id: 70, run_id: run, delivery: 'running' }} project="B" active />;
  const mounted = render(view(8), { wrapper: f.Wrapper });
  mounted.rerender(view(9)); expect(f.requests.calls[0].init.signal?.aborted).toBe(true);
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=9&after=0&project=B');
  await act(async () => { f.requests.calls[0].reply([{ run: 8, events: [{ seq: 99, kind: 'tool_call', label: 'search', text: 'late old work' }] }]);
    f.requests.calls[1].reply([{ run: 9, events: [{ seq: 3, kind: 'tool_call', label: 'search', text: 'new work' }] }]); });
  expect(screen.getByRole('button').textContent).toContain('new work'); expect(screen.getByRole('button').textContent).not.toContain('late old work');
  mounted.unmount();
});
it('starts work log at the top, follows pushes at bottom, holds reading offset above bottom, and preserves state across folds', async () => {
  const f = readFixture(), user = userEvent.setup();
  f.seed('B');
  const turn = { id: 76, run_id: 716, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  const row = (seq: number, text: string) => ({ seq, kind: 'tool_call', label: 'read_file', text, call: `c${seq}` });
  const push = (events: ReturnType<typeof row>[]) => act(() => f.store.log({
    project: 'B', design: true, after: 999,
    runs: [{ run: 716, header: 'run 716', open: true, events }],
  }));
  const { container } = render(<Progress turn={turn} project="B" active />, { wrapper: f.Wrapper });
  const box = container.querySelector('.chat-work-calls') as HTMLDivElement;
  let height = 500;
  Object.defineProperty(box, 'scrollHeight', { configurable: true, get: () => height });
  Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 });
  await act(async () => f.requests.calls[0].reply([
    { run: 716, header: 'run 716', open: true, events: [row(101, 'one'), row(102, 'two'), row(103, 'three')] },
  ]));
  // A pending run with rows shows the Astryx group row; its header is the toggle.
  const head = box.querySelector('[aria-expanded]') as HTMLElement;
  // First open with existing overflowing rows starts at the top.
  await user.click(head);
  expect(box.scrollTop).toBe(0);
  // Scrolling to bottom follows subsequent pushes.
  box.scrollTop = 300; fireEvent.scroll(box);
  height = 600; push([row(104, 'four')]);
  expect(box.scrollTop).toBe(600);
  // Reading above bottom keeps the reading offset on new pushes.
  box.scrollTop = 120; fireEvent.scroll(box);
  height = 700; push([row(105, 'five')]);
  expect(box.scrollTop).toBe(120);
  // Folding while at bottom remembers following even after hidden box drops scrollTop and receives pushes.
  box.scrollTop = 500; fireEvent.scroll(box);
  await user.click(head);
  expect(head.getAttribute('aria-expanded')).toBe('false');
  box.scrollTop = 0;
  height = 800; push([row(106, 'six')]);
  await user.click(head);
  expect(box.scrollTop).toBe(800);
  expect(box.textContent).toContain('six');
  // Folding while above bottom restores fold-time offset across a folded push and a no-push fold.
  box.scrollTop = 240; fireEvent.scroll(box);
  await user.click(head);
  box.scrollTop = 0;
  height = 900; push([row(107, 'seven')]);
  await user.click(head);
  expect(box.scrollTop).toBe(240);
  await user.click(head);
  box.scrollTop = 0;
  await user.click(head);
  expect(box.scrollTop).toBe(240);
});
it('starts an initially empty open work log at the top when its first rows arrive', async () => {
  const f = readFixture(), user = userEvent.setup();
  f.seed('B');
  const turn = { id: 77, run_id: 717, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  const { container } = render(<Progress turn={turn} project="B" active />, { wrapper: f.Wrapper });
  const box = container.querySelector('.chat-work-calls') as HTMLDivElement;
  let height = 0;
  Object.defineProperty(box, 'scrollHeight', { configurable: true, get: () => height });
  Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 });
  await act(async () => f.requests.calls[0].reply([]));
  await user.click(screen.getByRole('button', { name: /생각 중/ }));
  expect(box.scrollTop).toBe(0);
  height = 600;
  act(() => f.store.log({
    project: 'B', design: true, after: 203,
    runs: [{ run: 717, header: 'run 717', open: true, events: [
      { seq: 201, kind: 'tool_call', label: 'read_file', text: 'a' },
      { seq: 202, kind: 'tool_call', label: 'read_file', text: 'b' },
      { seq: 203, kind: 'tool_call', label: 'read_file', text: 'c' },
    ] }],
  }));
  expect(box.scrollTop).toBe(0);
});
it('hides partial later rows when an earlier continued run fails, shows all oldest-first after retry, and clears waiting when the run closes', async () => {
  const f = readFixture(), user = userEvent.setup();
  f.seed('B');
  const turn = { id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  const { container } = render(<Progress turn={turn} project="B" active />, { wrapper: f.Wrapper });
  const box = container.querySelector('.chat-work-calls') as HTMLDivElement;
  const area = screen.getByRole('region', { name: '작업 기록' });
  await act(async () => f.requests.calls[0].reply([{
    run: 700, header: 'run 700', open: true,
    events: [{ seq: 20, kind: 'note', label: 'continued_from', text: '600' }, { seq: 21, kind: 'tool_call', label: 'read_file', text: 'current.go' }],
  }]));
  await user.click(screen.getByRole('button', { name: /생각 중/ }));
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=600&after=0&project=B');
  expect(within(box).queryByText('current.go')).toBeNull();
  await act(async () => f.requests.calls[1].reply([{
    run: 600, header: 'run 600', open: false,
    events: [{ seq: 200, kind: 'note', label: 'continued_from', text: '500' }, { seq: 201, kind: 'tool_call', label: 'search', text: 'middle.go' }],
  }]));
  expect(f.requests.calls[2].path).toBe('/api/design/log?run=500&after=0&project=B');
  await act(async () => f.requests.calls[2].reply({ error: 'earlier log unavailable' }, 500));
  expect(within(area).getByRole('alert').textContent).toContain('earlier log unavailable');
  expect(within(box).queryByText('current.go')).toBeNull();
  expect(within(box).queryByText('middle.go')).toBeNull();
  expect(within(box).queryByText('run 700')).toBeNull();
  expect(within(box).queryByText('다음 이벤트 대기 중')).toBeNull();
  // Live push on run 700 while run 500 is failed must still not leak partial rows.
  act(() => f.store.log({
    project: 'B', design: true, after: 22,
    runs: [{ run: 700, header: 'run 700', open: true, events: [{ seq: 22, kind: 'tool_call', label: 'search', text: 'while-missing.go' }] }],
  }));
  expect(within(box).queryByText('while-missing.go')).toBeNull();
  await user.click(within(area).getByRole('button', { name: '다시 시도' }));
  expect(f.requests.calls[3].path).toBe('/api/design/log?run=500&after=0&project=B');
  await act(async () => f.requests.calls[3].reply([{
    run: 500, header: 'run 500', open: false,
    events: [{ seq: 100, kind: 'tool_call', label: 'read_file', text: 'first.go' }],
  }]));
  expect(within(area).queryByRole('alert')).toBeNull();
  const first = within(box).getByText('first.go'), middle = within(box).getByText('middle.go');
  const current = within(box).getByText('current.go'), pushed = within(box).getByText('while-missing.go');
  expect(first.compareDocumentPosition(middle) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(middle.compareDocumentPosition(current) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(current.compareDocumentPosition(pushed) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(within(box).getByText('다음 이벤트 대기 중')).toBeTruthy();
  // Closing the run clears the in-progress waiting indicator.
  act(() => f.store.log({
    project: 'B', design: true, after: 23,
    runs: [{ run: 700, header: 'run 700', open: false, events: [] }],
  }));
  expect(within(box).queryByText('다음 이벤트 대기 중')).toBeNull();
});
