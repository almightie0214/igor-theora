import { act, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleStore } from '../../data';
import type { ConsoleState } from '../../data';
import { Requests } from '../../data/test-helpers';
import { taskKey } from '../board/model';
import type { Group } from './model';
import { key, laidOut, mount, seed } from './test-helpers';

/** Observe metadata consumption outside snapshot calculation (the actual node
 * render), without replacing React components or modifying the production API. */
class RenderObservedStore extends ConsoleStore {
  readonly nodeReads = new Map<string, number>();
  private selecting = 0;
  private observed = new WeakSet<object>();
  override select<T>(select: (state: ConsoleState) => T): () => T {
    const read = super.select(select);
    return () => {
      this.selecting++;
      try {
        const result = read();
        this.observe(result);
        return result;
      } finally { this.selecting--; }
    };
  }
  private observe(value: unknown) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return;
    for (const entry of Object.values(value)) {
      if (!entry || typeof entry !== 'object' || !('nodes' in entry) || !('topology' in entry)) continue;
      const group = entry as Group;
      for (const node of Object.values(group.nodes)) {
        if (this.observed.has(node)) continue;
        this.observed.add(node);
        const outside = node.outside, identity = group.key + ':' + taskKey(node.task);
        Object.defineProperty(node, 'outside', { enumerable: true, configurable: true, get: () => {
          if (!this.selecting) this.nodeReads.set(identity, (this.nodeReads.get(identity) ?? 0) + 1);
          return outside;
        } });
      }
    }
  }
}
function replySearch(requests: Requests, index: number, store: ConsoleStore) {
  const matches = Object.entries(store.getSnapshot().sources).flatMap(([project, source]) =>
    [...(source.tasks ?? []), ...(source.graph_tasks ?? [])].map(row => ({ ...row, project })));
  requests.calls[index].reply({ q: 'needle', matches, goals: [], projects: [], partial: false });
}
it('does not render unchanged GraphScreen Goals/nodes after SSE and search re-response with equal membership', async () => {
  const requests = new Requests(), store = new RenderObservedStore(new ApiClient(requests.fetch));
  seed(store); store.setVisible(true);
  mount(store, '/tasks?view=graph&q=needle');
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => replySearch(requests, 0, store));
  await laidOut();
  await waitFor(() => expect(store.nodeReads.size).toBe(12));
  const before = new Map(store.nodeReads);
  await act(async () => store.rows({ source: 'A', tasks: [
    { id: 'T-2', goal: 'G-1', seq: 2, title: 'Updated title', status: 'done', links: ['T-1'], waits: [], execution: { selected: true } },
  ] }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  await act(async () => replySearch(requests, 1, store));
  const changed = '["A","G-1"]:' + key('T-2');
  expect(store.nodeReads.get(changed)).toBeGreaterThan(before.get(changed)!);
  for (const [identity, count] of before) {
    if (identity !== changed) expect(store.nodeReads.get(identity), identity).toBe(count);
  }
});
