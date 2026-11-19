import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import { graphData } from './model';
import { GraphNode } from './GraphNode';
import { group, key, laidOut, mount, node, seed } from './test-helpers';

it('shares unchanged Goal/Task projections and does not render unchanged node metadata', () => {
  const store = new ConsoleStore(); seed(store);
  const projects = ['A', 'B'].map(id => ({ id, name: id }));
  const read = store.select(state => graphData(state, projects, '', '', null));
  const initial = read();
  store.rows({ source: 'A', usage: { total: 42 } });
  expect(read()).toBe(initial);
  store.rows({ source: 'A', tasks: [{ id: 'b', goal: 'g', seq: 2, title: 'Changed', status: 'pending', links: ['a'] }] });
  const next = read();
  const a = '["A","g"]', b = '["B","g"]';
  expect(next[b]).toBe(initial[b]); expect(next['["B","h"]']).toBe(initial['["B","h"]']);
  expect(next[a]).not.toBe(initial[a]); expect(next[a].nodes[key('a')]).toBe(initial[a].nodes[key('a')]);
  expect(next[a].topology).toBe(initial[a].topology);
  store.rows({ source: 'A', tasks: [{ id: 'first', goal: 'g', seq: 0, title: 'Inserted before survivors', status: 'pending', links: [] }] });
  const inserted = read();
  expect(inserted[a].nodes[key('a')]).toBe(next[a].nodes[key('a')]);
  store.rows({ source: 'A', removed: { goals: [{ id: 'g' }] } });
  expect(read()[b]).toBe(inserted[b]);
  let titleReads = 0;
  const oldNode = initial[a].nodes[key('a')];
  const unchanged = { ...oldNode, task: { ...oldNode.task, get title() { titleReads++; return 'Stable'; } } };
  const onPick = () => {}, onOpen = () => {};
  const draw = (selected: boolean) => <svg><GraphNode node={unchanged} x={0} y={0} group="A/g" selected={false} onPick={onPick} onOpen={onOpen} />
    <GraphNode node={next[a].nodes[key('b')]} x={250} y={0} group="A/g" selected={selected} onPick={onPick} onOpen={onOpen} /></svg>;
  const mounted = render(draw(false));
  const reads = titleReads; expect(reads).toBeGreaterThan(0);
  mounted.rerender(draw(true));
  expect(titleReads).toBe(reads);
});
it('keeps server-only search membership and external edges while bulk action uses all unfinished tasks', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  seed(store, ['A']); store.setVisible(true);
  await act(async () => store.rows({ source: 'A',
    tasks: [
      { id: 'a', goal: 'g', seq: 1, title: 'Matched task', status: 'pending', links: ['outside/p'], before: ['outside/p'], execution: { selected: true } },
      { id: 'b', goal: 'g', seq: 2, title: 'Hidden not selected', status: 'pending', links: [], execution: { selected: false } },
    ], graph_tasks: [{ id: 'p', goal: 'outside', goal_seq: 9, seq: 9, title: 'Predecessor', status: 'done', links: [], spec: 'needle' }],
  }));
  mount(store, '/tasks?view=graph&q=needle');
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => requests.calls[0].reply({ q: 'needle', matches: [{ project: 'A', id: 'a', goal: 'g', seq: 1, title: 'Matched task', status: 'pending' }],
    goals: [], projects: [], partial: false }));
  await laidOut();
  expect(group().querySelectorAll('.graph-node')).toHaveLength(2);
  expect(group().querySelectorAll('[data-match]')).toHaveLength(1);
  expect(group().querySelector('.graph-node[data-outside]')?.textContent).toContain('Predecessor');
  expect(group().querySelectorAll('[data-edge-source]')).toHaveLength(1);
  const user = userEvent.setup();
  await user.click(within(group()).getByRole('button', { name: /전체 시작/ }));
  const dialog = await screen.findByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls.filter(call => call.path.startsWith('/execution'))).toHaveLength(1));
  const post = requests.calls.find(call => call.path.startsWith('/execution'))!;
  expect(JSON.parse(String(post.init.body))).toEqual({ project: 'A', scope: 'goal', target: 'g', action: 'start', expected_generation: 3 });
  await act(async () => post.reply({ project: 'A', accepted: true, generation: 4, control: { available: true, generation: 4 } }));
  expect(node(key('a')).textContent).toContain('Matched task');
});
