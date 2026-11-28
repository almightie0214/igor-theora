import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useAddress } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { deferred } from '../../data/test-helpers';
import { ShellServices } from '../../shell/ShellServices';
import { makeGoalDetail, makeTaskDetail } from '../detail/detail-test-fixture';
import { TaskDetail } from '../detail/TaskDetail';
import type { OverviewTask } from '../detail/OverviewTab';
import type { Event, EventBody, Run } from './types';

export const event = (seq: number, kind: string, extra: Partial<Event> = {}): Event => ({
  seq, kind, at: '2026-01-01T00:00:02Z', text: `event ${seq}`, ...extra,
});
export const run = (id: number, events: Event[] = [], extra: Partial<Run> = {}): Run => ({
  run: id, events, header: `run ${id} G-1/T-1/a1/implement-r1 [running]`, open: true, ...extra,
});
function filtered(entry: Run, after: number): Run {
  return { ...entry, events: entry.events.filter(item => item.seq > after), gates: entry.gates?.map(gate => filtered(gate, after)) };
}
export function fixture(runs: Run[] = []) {
  let task: OverviewTask = makeTaskDetail('A', 'G-1', 'T-1');
  const reads: string[] = [], copied: string[] = [];
  const rawSignals: (AbortSignal | null | undefined)[] = [];
  const rawGates: ReturnType<typeof deferred<Response>>[] = [];
  const bodies = new Map<number, EventBody>();
  let failure = false, bodyFailure = 0;
  const missingRuns = new Set<number>();
  const held = new Map<number, ReturnType<typeof deferred<Response>>>();
  const heldRuns = new Map<number, ReturnType<typeof deferred<Response>>>();
  const rawReply = (signal?: AbortSignal | null) => {
    rawSignals.push(signal);
    return rawGates.shift()?.promise ?? new Response('raw line 1\nraw line 2');
  };
  const eventReply = (seq: number) => {
    const wait = held.get(seq); held.delete(seq);
    if (wait) return wait.promise;
    return seq === bodyFailure ? Response.json({ error: 'body unavailable' }, { status: 500 })
      : Response.json(bodies.get(seq) ?? { text: `body ${seq}` });
  };
  const fetch = async (path: string, init?: RequestInit) => {
    reads.push(path);
    const url = new URL(path, 'http://console.local');
    if (url.pathname === '/api/task/G-1/T-1') return Response.json(task);
    if (url.pathname === '/api/goal/G-1') return Response.json(makeGoalDetail('A', 'G-1'));
    if (url.pathname === '/log/G-1/T-1') return rawReply(init?.signal);
    if (url.pathname !== '/api/log/G-1/T-1') return Response.json({ error: `unexpected ${path}` }, { status: 404 });
    if (url.searchParams.has('event')) return eventReply(Number(url.searchParams.get('event')));
    const id = Number(url.searchParams.get('run'));
    if (id) {
      const wait = heldRuns.get(id); heldRuns.delete(id);
      if (wait) return wait.promise;
    }
    if (failure || id && missingRuns.has(id)) return Response.json({ error: 'log unavailable' }, { status: 500 });
    const selected = id ? runs.filter(entry => entry.run === id) : runs.filter(entry => entry.run >= 10);
    return Response.json(selected.map(entry => filtered(entry, Number(url.searchParams.get('after') ?? 0))));
  };
  const api = new ApiClient(fetch), store = new ConsoleStore(api);
  store.setVisible(true);
  const seed = () => store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: {
    project: { id: 'A' }, tasks: [task], goals: [{ id: 'G-1' }], execution: { available: true, generation: 1 },
  } }] });
  seed();
  function Host({ active }: { active: boolean }) { return <TaskDetail address={useAddress()} active={active} copy={async text => { copied.push(text); }} />; }
  const wrap = (active: boolean) => <ConsoleDataProvider store={store}><ShellServices><Host active={active} /></ShellServices></ConsoleDataProvider>;
  return {
    reads, copied, bodies, store, api, rawSignals,
    holdRaw() { const wait = deferred<Response>(); rawGates.push(wait); return wait; },
    fail(value: boolean) { failure = value; },
    missing(...ids: number[]) { missingRuns.clear(); ids.filter(Boolean).forEach(id => missingRuns.add(id)); },
    bodyFailure(id: number) { bodyFailure = id; },
    task(next: Partial<OverviewTask>) { task = { ...task, ...next }; },
    hold(seq: number) { const wait = deferred<Response>(); held.set(seq, wait); return wait; },
    holdRun(id: number) { const wait = deferred<Response>(); heldRuns.set(id, wait); return wait; },
    push(entries: Run[], project = 'A', taskId = 'T-1') { act(() => store.log({ project, goal: 'G-1', task: taskId, after: 99, runs: entries })); },
    tables() { act(() => store.tables({ project: 'A', tables: ['task_inputs'] })); },
    reconnect() { act(seed); },
    mount(path = '/task/G-1/T-1?source=A') {
      localStorage.clear(); window.history.replaceState({}, '', path); api.setAddress(path);
      const mounted = render(wrap(true));
      return { ...mounted, user: userEvent.setup(),
        async navigate(href: string) { await act(async () => {
          api.setAddress(href); window.history.pushState({}, '', href); window.dispatchEvent(new PopStateEvent('popstate'));
        }); },
        active(value: boolean) { mounted.rerender(wrap(value)); },
      };
    },
  };
}
