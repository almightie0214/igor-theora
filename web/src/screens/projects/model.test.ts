import { expect, it } from 'vitest';
import { existingRepo, inspectActions, inspectBranches, inspectStatus, issueURL, pathName, projectEngine, projectExecutionNext, projectProgress, projectSummary } from './model';
import type { Inspect } from './model';
import { submitBody } from './useProjectForm';
import { gitInspect, projects, snapshot } from './test-helpers';

it.each([
  ['/home/me/repo/', 'repo'], ['C:\\work\\project\\', 'project'], ['', ''], ['/', ''],
])('derives a project name from %s', (path, name) => expect(pathName(path)).toBe(name));
it.each([
  ['missing', '폴더 없음'], ['empty', '빈 폴더'], ['no_git', 'git 없음'], ['git', 'git 있음 · topic'], ['invalid', ''],
])('describes inspection state %s', (state, text) => expect(inspectStatus({ state, branch: 'topic' })).toBe(text));
it('distinguishes an already configured project, suppresses invalid plans and detects existing repositories', () => {
  expect(inspectStatus(gitInspect)).toBe('Theora 프로젝트 · 목록에만 추가');
  expect(inspectActions({ state: 'invalid' }, false)).toBe('');
  expect(inspectActions({ state: 'git', failures: ['blocked'] }, false)).toBe('');
  expect(inspectActions({ state: 'missing' }, true)).toBe('clone 뒤 결정');
  for (const data of [gitInspect, { state: 'invalid', actions: { init: false } }, { state: 'empty', head: 'main' }]) expect(existingRepo(data)).toBe(true);
  expect(existingRepo({ state: 'empty' })).toBe(false);
  expect(inspectBranches({ state: 'git', branches: ['topic'], branch: 'main', head: 'main' })).toEqual(['topic', 'main']);
});
it.each([
  [gitInspect, 'main', '', false],
  [{ state: 'empty', branch: 'main' }, '', 'main', false],
  [gitInspect, '', 'topic', true],
] as const)('creates the branch contract for %j', (data, choice, branch, fresh) => {
  const body = submitBody({ kind: 'add' }, { path: '/repo', inspect: { path: '/repo', data: data as Inspect }, name: '', prefix: 'G', start: 'init', clone: '', choice, branch });
  expect(body).toEqual({ path: '/repo', branch: choice || branch, new_branch: fresh });
});
it('refuses an add without a current inspection and totals only open plus finished Task counts', () => {
  const values = { path: '/new', inspect: { path: '/old', data: gitInspect }, name: '', prefix: '', start: 'init', clone: '', choice: '', branch: 'main' };
  expect(submitBody({ kind: 'add' }, values)).toBeNull();
  const source = snapshot(projects[0]);
  expect(projectProgress({ ...source, goals: [...source.goals!, { id: 'closed', status: 'closed', total: 100, done: 50 }] })).toEqual({ done: 3, total: 5 });
  expect(projectProgress()).toEqual({ done: 0, total: 0 });
  expect(projectSummary([
    { ...projects[0], snapshot: { ...source, goals: [...source.goals!, { id: 'done-g', status: 'done' }, { id: 'closed-g', status: 'closed' }] } },
    { ...projects[1], error: 'offline', snapshot: snapshot(projects[1]) },
    { id: 'C', name: 'Gamma' },
  ])).toEqual({ projects: 3, goals: 2, running: 1, pending: 5 });
});
it.each([
  [undefined, '상태 확인 불가'], [{ state: 'stopped' }, '엔진 꺼짐'],
  [{ state: 'running', projects: [{ path: '/repo', status: 'leaving', reason: 'reason' }] }, '내보내는 중'],
  [{ state: 'running', projects: [] }, '맡지 못함'],
])('shows source engine membership honestly for %j', (engine, label) => {
  expect(projectEngine({ id: 'A', name: 'A', path: '/repo', snapshot: { engine } }).label).toBe(label);
});
it.each([
  [undefined, ''], ['http://example.org/repo', ''], ['https://example.org/repo', 'https://example.org/repo/issues/10'],
])('only links issues for https repository %s', (repo, expected) => expect(issueURL({ id: 'g', issue: 10 }, repo)).toBe(expected));

const off = { goal: 'g', status: 'ready' as const, execution: { selected: false } };
const on = { ...off, execution: { selected: true } };
const excluded = [
  { ...off, status: 'done' as const }, { ...off, closed: true },
  { ...off, status: 'blocked' as const, blocked_reason: 'closed: done' }, { ...off, goal: 'theora-review' },
];
const executionCases: { name: string; tasks: Parameters<typeof projectExecutionNext>[0]; next: 'start' | 'stop' }[] = [
  { name: 'empty', tasks: [], next: 'start' },
  { name: 'off', tasks: [off], next: 'start' },
  { name: 'partially selected', tasks: [on, off], next: 'start' },
  { name: 'all selected', tasks: [on, on], next: 'stop' },
  { name: 'active but not selected', tasks: [{ ...off, execution: { active: true } }], next: 'stop' },
  { name: 'stopping with selected and active flags', tasks: [on, { ...on, execution: { stopping: true, selected: true, active: true } }], next: 'start' },
  { name: 'ignores done, closed and internal Goals', tasks: [on, ...excluded], next: 'stop' },
  { name: 'excluded only', tasks: excluded, next: 'start' },
  { name: 'blocked is still a member', tasks: [on, { ...off, status: 'blocked' }], next: 'start' },
  { name: 'no execution state', tasks: [{ ...off, execution: undefined }], next: 'start' },
  { name: 'pending start', tasks: [{ ...off, execution_pending: 'start' }], next: 'stop' },
  { name: 'pending restart', tasks: [{ ...off, execution_pending: 'restart' }], next: 'stop' },
  { name: 'pending stop', tasks: [{ ...on, execution_pending: 'stop' }], next: 'start' },
];
it.each(executionCases)('chooses the project action for $name', ({ tasks, next }) => expect(projectExecutionNext(tasks)).toBe(next));
