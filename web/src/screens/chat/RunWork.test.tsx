import { act, render, screen } from '@testing-library/react';
import { ChatToolCalls } from '@astryxdesign/core/Chat';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { useTaskLog } from '../../data';
import { readFixture } from '../workspace/test-harness';
import { useWorkChain, WorkStatus } from './RunWork';
import { useWorkCalls } from './WorkEvents';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

function ChainHost({ project, run, active = true }: { project: string; run: number; active?: boolean }) {
  const log = useTaskLog({ project, design: true, run }, active);
  const chain = useWorkChain(log, project, active, run);
  const { calls } = useWorkCalls(chain.missing ? [] : chain.runs, project, active);
  return <><ChatToolCalls calls={calls} defaultIsExpanded /><WorkStatus chain={chain} active={active} /></>;
}

it('loads ancestor design runs through /api/design/log, retries failed ancestors, and ignores legacy task-keyed pushes', async () => {
  const f = readFixture(), user = userEvent.setup();
  f.seed('B');
  render(<ChainHost project="B" run={20} />, { wrapper: f.Wrapper });
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design/log?run=20&after=0&project=B']);
  await act(async () => f.requests.calls[0].reply([{
    run: 20, header: 'run 20 design [running]', open: true,
    events: [
      { seq: 10, kind: 'note', label: 'continued_from', text: '19' },
      { seq: 11, kind: 'tool_call', label: 'search', text: 'latest.go' },
    ],
  }]));
  expect(f.requests.calls[1].path).toBe('/api/design/log?run=19&after=0&project=B');
  await act(async () => f.requests.calls[1].reply({ error: 'ancestor unavailable' }, 500));
  expect(screen.getByRole('alert').textContent).toContain('ancestor unavailable');
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(f.requests.calls[2].path).toBe('/api/design/log?run=19&after=0&project=B');
  await act(async () => f.requests.calls[2].reply([{
    run: 19, header: 'run 19 design [succeeded]', open: false,
    events: [{ seq: 5, kind: 'tool_call', label: 'read_file', text: 'earlier.go' }],
  }]));
  expect(screen.queryByRole('alert')).toBeNull();
  // The ancestor's rows come first in one list; the open run ends with the waiting row.
  const earlier = screen.getByText('earlier.go'), latest = screen.getByText('latest.go');
  expect(earlier.compareDocumentPosition(latest) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getByText('다음 이벤트 대기 중')).toBeTruthy();

  act(() => f.store.log({
    project: 'B', goal: 'theora-designer', task: 'designer', after: 12,
    runs: [{ run: 20, events: [{ seq: 12, kind: 'tool_call', label: 'search', text: 'legacy.go' }] }],
  }));
  expect(screen.queryByText(/legacy\.go/)).toBeNull();

  act(() => f.store.log({
    project: 'B', design: true, after: 13,
    runs: [{ run: 20, header: 'run 20 design [succeeded]', open: false, events: [{ seq: 13, kind: 'tool_call', label: 'search', text: 'live-design.go' }] }],
  }));
  expect(screen.getByText(/live-design\.go/)).toBeTruthy();
  expect(screen.queryByText('다음 이벤트 대기 중')).toBeNull();
});
