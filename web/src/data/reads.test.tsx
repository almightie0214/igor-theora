import { StrictMode } from 'react';
import { act, render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ApiError } from './errors';
import { RoundReader, useRoundRead } from './reads';
import { deferred } from './test-helpers';

type Call<T> = {
  signal: AbortSignal;
  previous: T | undefined;
  resolve: (value: T) => void;
  reject: (error: unknown) => void;
};

function recorder<T>() {
  const calls: Call<T>[] = [];
  const run = (signal: AbortSignal, previous: T | undefined) => {
    let resolve!: (value: T) => void;
    let reject!: (error: unknown) => void;
    const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
    calls.push({ signal, previous, resolve, reject });
    return promise;
  };
  return { calls, run };
}

const flush = () => Promise.resolve().then(() => Promise.resolve());

it.each([
  ['signals', (reader: RoundReader<string>, run: ReturnType<typeof recorder<string>>['run']) => {
    reader.sync({ target: 'A', signal: 's2', visible: true, run });
    reader.sync({ target: 'A', signal: 's3', visible: true, run });
  }],
  ['signal+refresh', (reader: RoundReader<string>, run: ReturnType<typeof recorder<string>>['run']) => {
    reader.sync({ target: 'A', signal: 's2', visible: true, refresh: 1, run });
    reader.sync({ target: 'A', signal: 's3', visible: true, refresh: 2, run });
  }],
  ['refresh+signal', (reader: RoundReader<string>, run: ReturnType<typeof recorder<string>>['run']) => {
    reader.sync({ target: 'A', signal: 's2', visible: true, refresh: 1, run });
    reader.sync({ target: 'A', signal: 's2', visible: true, refresh: 2, run });
  }],
] as const)('coalesces %s during an in-flight round into exactly one follow-up without aborting the first', async (_mode, burst) => {
  const reader = new RoundReader<string>(), { calls, run } = recorder<string>();
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  expect(calls).toHaveLength(1);
  expect(reader.getSnapshot()).toMatchObject({ running: true, fresh: false, confirmed: false });
  burst(reader, run);
  expect(calls).toHaveLength(1);
  expect(calls[0].signal.aborted).toBe(false);
  calls[0].resolve('first');
  await flush();
  expect(calls).toHaveLength(2);
  expect(calls[1].previous).toBe('first');
  expect(reader.getSnapshot()).toMatchObject({ data: 'first', running: true, fresh: false, confirmed: true });
  calls[1].resolve('second');
  await flush();
  expect(calls).toHaveLength(2);
  expect(reader.getSnapshot()).toMatchObject({ data: 'second', running: false, fresh: true, confirmed: true });
});

it.each(['target', 'hide', 'unmount'] as const)('aborts on %s and ignores late replies and errors from the cancelled round', async reason => {
  const reader = new RoundReader<string>(), { calls, run } = recorder<string>();
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  expect(calls).toHaveLength(1);
  if (reason === 'target') {
    reader.sync({ target: 'B', signal: 's1', visible: true, run });
    expect(calls[0].signal.aborted).toBe(true);
    expect(calls).toHaveLength(2);
    expect(reader.getSnapshot()).toMatchObject({ target: 'B', running: true, fresh: false, confirmed: false });
    expect(reader.getSnapshot().data).toBeUndefined();
    calls[0].resolve('stale A');
    await flush();
    expect(reader.getSnapshot().data).toBeUndefined();
    calls[1].resolve('fresh B');
    await flush();
    expect(reader.getSnapshot()).toMatchObject({ target: 'B', data: 'fresh B', running: false, fresh: true, confirmed: true });
    return;
  }
  if (reason === 'hide') reader.sync({ target: 'A', signal: 's1', visible: false, run });
  else reader.pause();
  expect(calls[0].signal.aborted).toBe(true);
  expect(reader.getSnapshot()).toMatchObject({ running: false, fresh: false, confirmed: false });
  calls[0].resolve('late value');
  await flush();
  expect(reader.getSnapshot().data).toBeUndefined();
  if (reason === 'hide') {
    reader.sync({ target: 'A', signal: 's1', visible: true, run });
    expect(calls).toHaveLength(2);
    calls[1].resolve('recovered');
    await flush();
    expect(reader.getSnapshot()).toMatchObject({ data: 'recovered', running: false, fresh: true, confirmed: true });
  }
});

it.each([
  { name: 'clean return does not reread', changeWhileHidden: false, expected: 1 },
  { name: 'signal change while hidden reads once on return', changeWhileHidden: true, expected: 2 },
])('visibility return: $name', async ({ changeWhileHidden, expected }) => {
  const reader = new RoundReader<string>(), { calls, run } = recorder<string>();
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  calls[0].resolve('v1');
  await flush();
  expect(reader.getSnapshot()).toMatchObject({ data: 'v1', fresh: true, confirmed: true });
  reader.sync({ target: 'A', signal: 's1', visible: false, run });
  if (changeWhileHidden) {
    reader.sync({ target: 'A', signal: 's2', visible: false, run });
    reader.sync({ target: 'A', signal: 's3', visible: false, run });
  }
  expect(calls).toHaveLength(1);
  reader.sync({ target: 'A', signal: changeWhileHidden ? 's3' : 's1', visible: true, run });
  expect(calls).toHaveLength(expected);
  if (changeWhileHidden) {
    expect(reader.getSnapshot()).toMatchObject({ data: 'v1', running: true, fresh: false, confirmed: true });
    calls[1].resolve('v3');
    await flush();
    expect(reader.getSnapshot()).toMatchObject({ data: 'v3', running: false, fresh: true, confirmed: true });
  }
});

it('retains last data and its error through the retry round, then clears the error on success', async () => {
  const reader = new RoundReader<string>(), { calls, run } = recorder<string>();
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  calls[0].resolve('v1');
  await flush();
  reader.sync({ target: 'A', signal: 's2', visible: true, run });
  calls[1].reject(new Error('offline'));
  await flush();
  expect(reader.getSnapshot()).toMatchObject({ data: 'v1', running: false, fresh: false, confirmed: false });
  expect(reader.getSnapshot().error?.message).toBe('offline');
  // Unrelated sync with the same signal does not spin a retry loop.
  reader.sync({ target: 'A', signal: 's2', visible: true, run });
  expect(calls).toHaveLength(2);
  // The retry round keeps the failure so an error notice cannot flicker while it runs.
  reader.sync({ target: 'A', signal: 's3', visible: true, run });
  expect(calls).toHaveLength(3);
  expect(reader.getSnapshot()).toMatchObject({ data: 'v1', running: true, fresh: false, confirmed: false });
  expect(reader.getSnapshot().error?.message).toBe('offline');
  calls[2].resolve('v3');
  await flush();
  expect(reader.getSnapshot()).toMatchObject({ data: 'v3', running: false, fresh: true, confirmed: true });
  expect(reader.getSnapshot().error).toBeUndefined();
});

it('treats ApiError cancelled without setting an error and retries on visibility return', async () => {
  const reader = new RoundReader<string>(), { calls, run } = recorder<string>();
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  calls[0].reject(new ApiError('cancelled', 'cancelled', { id: 1, address: '', path: '/api/x' }));
  await flush();
  expect(reader.getSnapshot()).toMatchObject({ running: false, fresh: false, confirmed: false });
  expect(reader.getSnapshot().error).toBeUndefined();
  reader.sync({ target: 'A', signal: 's1', visible: false, run });
  reader.sync({ target: 'A', signal: 's1', visible: true, run });
  expect(calls).toHaveLength(2);
  calls[1].resolve('ok');
  await flush();
  expect(reader.getSnapshot()).toMatchObject({ data: 'ok', fresh: true, confirmed: true });
});

it('hooks into React with useSyncExternalStore, StrictMode replay, and unmount abort', async () => {
  const calls: { signal: AbortSignal; gate: ReturnType<typeof deferred<string>> }[] = [];
  function Probe({ target, signal, visible }: { target: string; signal: string; visible: boolean }) {
    const state = useRoundRead<string>({
      target, signal, visible,
      run: abort => {
        const gate = deferred<string>();
        calls.push({ signal: abort, gate });
        return gate.promise;
      },
    });
    return <output data-testid="round">{JSON.stringify({ ...state, error: state.error?.message })}</output>;
  }
  const view = (props: { target: string; signal: string; visible: boolean }) => <StrictMode><Probe {...props} /></StrictMode>;
  const mounted = render(view({ target: 'A', signal: 's1', visible: true }));
  expect(calls).toHaveLength(2);
  expect(calls[0].signal.aborted).toBe(true);
  expect(calls[1].signal.aborted).toBe(false);
  mounted.rerender(view({ target: 'A', signal: 's2', visible: true }));
  expect(calls).toHaveLength(2);
  expect(calls[1].signal.aborted).toBe(false);
  await act(async () => calls[1].gate.resolve('first'));
  expect(calls).toHaveLength(3);
  expect(JSON.parse(screen.getByTestId('round').textContent || '{}')).toMatchObject({
    data: 'first', running: true, fresh: false, confirmed: true,
  });
  mounted.unmount();
  expect(calls[2].signal.aborted).toBe(true);
  await act(async () => calls[2].gate.resolve('late'));
});

it('handles non-monotonic s1 -> s2 -> s1 signals across failure recovery, hidden return, and in-flight follow-up', async () => {
  // 1. Failure on s2 followed by returning to s1 must not stick in error or project fresh:true.
  const failed = new RoundReader<string>(), rec1 = recorder<string>();
  failed.sync({ target: 'A', signal: 's1', visible: true, run: rec1.run });
  rec1.calls[0].resolve('v1');
  await flush();
  failed.sync({ target: 'A', signal: 's2', visible: true, run: rec1.run });
  rec1.calls[1].reject(new Error('boom'));
  await flush();
  expect(failed.project('A', 's1')).toMatchObject({ data: 'v1', fresh: false, confirmed: false });
  expect(failed.project('A', 's2')).toMatchObject({ data: 'v1', fresh: false, confirmed: false });
  failed.sync({ target: 'A', signal: 's2', visible: true, run: rec1.run });
  expect(rec1.calls).toHaveLength(2);
  failed.sync({ target: 'A', signal: 's1', visible: true, run: rec1.run });
  expect(rec1.calls).toHaveLength(3);
  expect(failed.project('A', 's1')).toMatchObject({ data: 'v1', running: true, fresh: false, confirmed: false });
  expect(failed.project('A', 's1').error?.message).toBe('boom');
  rec1.calls[2].resolve('v1-retry');
  await flush();
  expect(failed.project('A', 's1')).toMatchObject({ data: 'v1-retry', running: false, fresh: true, confirmed: true });

  // 2. Hidden s1 -> s2 -> s1 must invalidate confirmedDemand and reread once on return.
  const hidden = new RoundReader<string>(), rec2 = recorder<string>();
  hidden.sync({ target: 'A', signal: 's1', visible: true, run: rec2.run });
  rec2.calls[0].resolve('v1');
  await flush();
  hidden.sync({ target: 'A', signal: 's1', visible: false, run: rec2.run });
  hidden.sync({ target: 'A', signal: 's2', visible: false, run: rec2.run });
  hidden.sync({ target: 'A', signal: 's1', visible: false, run: rec2.run });
  expect(rec2.calls).toHaveLength(1);
  expect(hidden.project('A', 's1')).toMatchObject({ data: 'v1', running: false, fresh: false, confirmed: true });
  hidden.sync({ target: 'A', signal: 's1', visible: true, run: rec2.run });
  expect(rec2.calls).toHaveLength(2);
  expect(hidden.project('A', 's1')).toMatchObject({ data: 'v1', running: true, fresh: false, confirmed: true });
  rec2.calls[1].resolve('v1-return');
  await flush();
  expect(hidden.project('A', 's1')).toMatchObject({ data: 'v1-return', running: false, fresh: true, confirmed: true });

  // 3. In-flight s1 -> s2 -> s1 must run one follow-up with fresh:false until follow-up finishes.
  const inflight = new RoundReader<string>(), rec3 = recorder<string>();
  inflight.sync({ target: 'A', signal: 's1', visible: true, run: rec3.run });
  inflight.sync({ target: 'A', signal: 's2', visible: true, run: rec3.run });
  inflight.sync({ target: 'A', signal: 's1', visible: true, run: rec3.run });
  expect(rec3.calls).toHaveLength(1);
  expect(rec3.calls[0].signal.aborted).toBe(false);
  rec3.calls[0].resolve('first');
  await flush();
  expect(rec3.calls).toHaveLength(2);
  expect(inflight.getSnapshot()).toMatchObject({ data: 'first', running: true, fresh: false, confirmed: true });
  expect(inflight.project('A', 's1')).toMatchObject({ data: 'first', running: true, fresh: false, confirmed: true });
  rec3.calls[1].resolve('second');
  await flush();
  expect(inflight.project('A', 's1')).toMatchObject({ data: 'second', running: false, fresh: true, confirmed: true });
});

it('ignores late failures from aborted unmount/hide rounds and rejects first-A replies across target A -> B -> A', async () => {
  const leaving = new RoundReader<string>(), rec = recorder<string>();
  leaving.sync({ target: 'A', signal: 's1', visible: true, run: rec.run });
  leaving.pause();
  expect(rec.calls[0].signal.aborted).toBe(true);
  rec.calls[0].reject(new Error('aborted failure'));
  await flush();
  expect(leaving.getSnapshot().error).toBeUndefined();
  expect(leaving.getSnapshot().running).toBe(false);

  const aba = new RoundReader<string>(), recAba = recorder<string>();
  aba.sync({ target: 'A', signal: 's1', visible: true, run: recAba.run });
  aba.sync({ target: 'B', signal: 's1', visible: true, run: recAba.run });
  aba.sync({ target: 'A', signal: 's1', visible: true, run: recAba.run });
  expect(recAba.calls).toHaveLength(3);
  expect(recAba.calls[0].signal.aborted).toBe(true);
  expect(recAba.calls[1].signal.aborted).toBe(true);
  recAba.calls[0].resolve('stale first A');
  recAba.calls[1].reject(new Error('late B failure'));
  await flush();
  expect(aba.getSnapshot()).toMatchObject({ target: 'A', running: true, fresh: false, confirmed: false });
  expect(aba.getSnapshot().data).toBeUndefined();
  expect(aba.getSnapshot().error).toBeUndefined();
  recAba.calls[2].resolve('fresh second A');
  await flush();
  expect(aba.getSnapshot()).toMatchObject({ target: 'A', data: 'fresh second A', running: false, fresh: true, confirmed: true });
});
