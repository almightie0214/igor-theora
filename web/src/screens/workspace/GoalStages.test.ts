import { expect, it } from 'vitest';
import type { TaskRow } from '../detail/useTaskDetail';
import { goalStage } from './GoalStages';
import { taskDepths } from './TaskList';

const row = (id: string, status: string, extra: Partial<TaskRow> = {}) =>
  ({ id, goal: 'g', title: id, status, human_questions: [], pending_inputs: [], ...extra }) as unknown as TaskRow;

it('places a registered Goal on Task 실행, 최종 검토, 착륙 or all done from its Tasks', () => {
  const review = (status: string) => row('r', status, { goal_review: true });
  expect(goalStage('open', [])).toBe(2);
  expect(goalStage('running', [row('a', 'done'), row('b', 'running'), review('pending')])).toBe(2);
  expect(goalStage('running', [row('a', 'done'), row('b', 'done'), review('running')])).toBe(3);
  expect(goalStage('running', [row('a', 'done'), review('done')])).toBe(4);
  expect(goalStage('running', [row('a', 'done'), row('x', 'pending', { closed: true })])).toBe(4);
  expect(goalStage('done', [row('a', 'done')])).toBe(5);
});

it('groups Tasks by dependency depth and keeps the Goal review apart', () => {
  const tasks = [
    row('a', 'done'), row('b', 'done'), row('c', 'running', { deps: ['a'] }),
    row('d', 'pending', { deps: ['g/c', 'b'] }), row('e', 'pending', { deps: ['other/x'] }),
    row('r', 'pending', { deps: ['d'], goal_review: true }),
  ];
  expect(taskDepths(tasks)).toEqual([1, 1, 2, 3, 1, 0]);
});
