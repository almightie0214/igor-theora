import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
beforeEach(() => { applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }); });
import { readFixture } from '../workspace/test-harness';
import { activity, elapsed, Progress, ProgressClockContext } from './Progress';
import { continuedFrom } from './RunWork';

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
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/log/theora-designer/designer?after=0&run=8&project=B']);
  await act(async () => f.requests.calls[0].reply([
    { run: 7, header: 'Earlier', events: [{ seq: 1, kind: 'tool_call', text: 'earlier work' }] },
    { run: 8, header: 'Current', events: [{ seq: 2, kind: 'note', label: 'continued_from', text: '7' }, { seq: 3, kind: 'tool_call', label: 'search', text: 'current work', call: 'c' }] },
    { run: 9, header: 'Unrelated', events: [{ seq: 4, text: 'unrelated work' }] },
  ]));
  const head = screen.getByRole('button', { name: /생각 중.*검색하는 중 · current work/ });
  await user.click(head); expect(head.getAttribute('aria-expanded')).toBe('true');
  expect(f.requests.calls).toHaveLength(2);
  expect(f.requests.calls[1].path).toBe('/api/log/theora-designer/designer?after=0&run=7&project=B');
  await act(async () => f.requests.calls[1].reply([{ run: 7, header: 'Earlier', events: [{ seq: 100, kind: 'note', label: 'continued_from', text: '8' }] }]));
  expect(screen.getByText('Earlier')).toBeTruthy(); expect(screen.getByText('Current')).toBeTruthy(); expect(screen.queryByText('Unrelated')).toBeNull();
  expect(f.requests.calls).toHaveLength(2);
  act(() => f.store.log({ project: 'A', goal: 'theora-designer', task: 'designer', after: 20, runs: [{ run: 8, events: [{ seq: 20, text: 'foreign work' }] }] }));
  expect(screen.queryByText(/foreign work/)).toBeNull();
  mounted.rerender(view(false)); expect(f.requests.calls).toHaveLength(2);
  mounted.rerender(view());
  await waitFor(() => expect(f.requests.calls).toHaveLength(4));
  expect(f.requests.calls.slice(2).map(call => call.path).sort()).toEqual([
    '/api/log/theora-designer/designer?after=100&run=7&project=B', '/api/log/theora-designer/designer?after=3&run=8&project=B',
  ]);
  expect(head.getAttribute('aria-expanded')).toBe('true');
  await act(async () => f.requests.calls.slice(2).forEach(call => call.reply([{ run: 8, events: [{ seq: 5, kind: 'tool_result', call: 'c', text: 'gap result' }] }])));
  expect(head.textContent).toContain('모델 응답을 기다리는 중');
  expect(screen.getByText(/gap result/, { selector: 'summary span' })).toBeTruthy();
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
  expect(f.requests.calls[1].path).toBe('/api/log/theora-designer/designer?after=0&run=8&project=B');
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
  expect(f.requests.calls[1].path).toContain('after=0&run=9&project=B');
  await act(async () => { f.requests.calls[0].reply([{ run: 8, events: [{ seq: 99, kind: 'tool_call', label: 'search', text: 'late old work' }] }]);
    f.requests.calls[1].reply([{ run: 9, events: [{ seq: 3, kind: 'tool_call', label: 'search', text: 'new work' }] }]); });
  expect(screen.getByRole('button').textContent).toContain('new work'); expect(screen.getByRole('button').textContent).not.toContain('late old work');
  mounted.unmount();
});
