import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { boardData, createBoardProjection, goalKey, goalLabel, searchMessage, taskAnswerWaiting, taskEnded, taskHint, taskIndex, taskKey, taskLabel, taskStatus } from './model';
import type { BoardTask } from './model';
import { fixture, projects, result, task } from './search-test-helpers';

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) }));

it.each<[Partial<BoardTask>, string, string]>([
  [{}, 'pending', ''],
  [{ status: 'running', stage: 'review', attempt: 2, round: 3 }, 'running', '검토 · 시도 2 · 검토 3회차'],
  [{ status: 'running' }, 'running', '단계 대기 · 시도 — · 검토 0회차'],
  [{ status: 'running', execution: {} }, 'pending', '시작 대기'],
  [{ status: 'ready', execution: { active: true } }, 'running', '실행 중 · 시도 — · 검토 0회차'],
  [{ status: 'pending', execution: { selected: true } }, 'pending', '실행 대기 · 선행 대기: '],
  [{ status: 'running', execution: { stopping: true, active: true } }, 'running', '일시정지 중 · 중단·정리 확인 대기'],
  [{ status: 'blocked', blocked_reason: 'closed: reason\nsecond line' }, 'blocked', 'closed: reason'],
  [{ status: 'blocked', blocked_reason: 'reason\nsecond line', execution: {} }, 'blocked', 'reason'],
  [{ status: 'paused', pause_reason: 'answer_wait', human_questions: [{ seq: 1 }] }, 'paused', '답 대기'],
  [{ status: 'paused', pause_reason: 'answer_wait', human_questions: [], execution: {} }, 'paused', '일시정지 · 시작 대기'],
  [{ status: 'paused', execution: { selected: true } }, 'paused', '일시정지 · 실행 대기'],
  [{ status: 'paused', switch_wait: true, execution: { selected: true } }, 'paused', '엔진 교체 대기'],
  [{ status: 'paused', switch_wait: true, pause_reason: 'answer_wait', human_questions: [{ seq: 1 }] }, 'paused', '답 대기'],
  [{ status: 'done', pending_inputs: [{ id: 1, kind: 'tell' }] }, 'done', ''],
])('uses shared status and progress precedence for %o', (fields, status, hint) => {
  const row = task(fields);
  expect(taskStatus(row)).toBe(status); expect(taskHint(row)).toBe(hint);
});

it.each([
  ['human_answer', '답 접수 · 전달 대기'], ['tell', '지시 접수 · 전달 대기'], ['redirect', '입력 접수 · 전달 대기'],
])('prefixes progress with the newest %s input regardless of array order', (kind, expected) => {
  const row = task({ pending_inputs: [{ id: 10, kind }, { id: 1, kind: 'old' }], status: 'paused',
    pause_reason: 'answer_wait', human_questions: [{ seq: 1 }] });
  expect(taskHint(row)).toBe(expected + ' · 답 대기');
  expect(taskAnswerWaiting(row)).toBe(true);
});

it.each(['pending', 'ready', 'execution'] as const)('resolves %s dependency labels only in their source and preserves missing references', mode => {
  const rows = [
    task({ project: 'B', id: 'local', seq: 99 }),
    task({ project: 'B', goal: 'foreign', id: 'only', seq: 55, goal_seq: 4 }),
    task({ id: 'local', seq: 7 }),
    task({ goal: 'other', id: 'remote', seq: 8, goal_seq: 12 }),
  ];
  const indexed = taskIndex(rows);
  const cases: readonly [string, readonly string[], string][] = [
    ['same Goal', ['local'], 'T-7'],
    ['other Goal', ['other/remote'], 'AL-12 T-8'],
    ['other project only', ['foreign/only'], 'foreign/only'],
    ['missing dependency', ['missing'], 'missing'],
    ['combined', ['local', 'other/remote', 'foreign/only', 'missing'], 'T-7, AL-12 T-8, foreign/only, missing'],
  ];
  const prefix = mode === 'pending' ? '선행 대기: ' : '파일 대기: ';
  for (const [, refs, expected] of cases) {
    const row = task(mode === 'pending' ? { status: 'pending', deps: refs }
      : { waits: refs, ...(mode === 'execution' ? { execution: {} } : {}) });
    expect(taskHint(row, rows, projects)).toBe(prefix + expected);
    expect(taskHint(row, indexed, projects)).toBe(prefix + expected);
  }
});

it('caches boardData across tables notices, other sources and unrelated snapshot fields, recomputing on watched changes', () => {
  const { store } = fixture();
  const project = createBoardProjection();
  const initial = project(store.getSnapshot(), projects, 'A');
  expect(initial.all).toHaveLength(1);
  store.tables({ project: 'A', tables: ['tasks', 'goals'] });
  expect(project(store.getSnapshot(), projects, 'A')).toBe(initial);
  store.rows({ source: 'B', tasks: [task({ project: 'B', title: 'Beta changed' })] });
  expect(project(store.getSnapshot(), projects, 'A')).toBe(initial);
  store.rows({ source: 'A', inbox: [{ key: 'notice' }] });
  expect(project(store.getSnapshot(), projects, 'A')).toBe(initial);
  store.rows({ source: 'A', tasks: [task({ title: 'Alpha changed' })] });
  const updated = project(store.getSnapshot(), projects, 'A');
  expect(updated).not.toBe(initial);
  expect(updated.rows[0].title).toBe('Alpha changed');
  const searched = project(store.getSnapshot(), projects, 'A', 'needle', result('needle', [task({ title: 'Stale' })]));
  expect(searched).not.toBe(updated);
  expect(project(store.getSnapshot(), projects, 'A', 'needle', result('needle', [task({ title: 'Stale' })]))).not.toBe(searched);
});

it('keeps source-aware identities, labels and terminal status distinct', () => {
  const a = task(), b = task({ project: 'B' }), other = task({ goal: 'other' });
  expect(new Set([taskKey(a), taskKey(b), taskKey(other)]).size).toBe(3);
  expect(goalKey({ project: 'A', id: 'g' })).not.toBe(goalKey({ project: 'B', id: 'g' }));
  expect(taskLabel(a)).toBe('T-1'); expect(taskLabel({ id: 'slug' })).toBe('slug');
  expect(goalLabel({ project: 'A', id: 'g', seq: 3 }, projects)).toBe('AL-3');
  expect(goalLabel({ project: 'unknown', id: 'g', seq: 3 }, projects)).toBe('G-3');
  expect(goalLabel({ project: 'A', id: 'g' }, projects)).toBe('g');
  expect(taskEnded(task({ status: 'done' }))).toBe(true);
  expect(taskEnded(task({ status: 'blocked', blocked_reason: 'closed: user' }))).toBe(true);
  expect(taskEnded(task({ status: 'blocked', blocked_reason: 'failure' }))).toBe(false);
});

it('projects server match membership with live rows, supplements missing heads, and never changes snapshots or responses', () => {
  const { store } = fixture();
  store.rows({ source: 'A', tasks: [task({ title: 'Unrelated live metadata', spec: '' })] });
  const response = result('SPEC only', [task({ title: 'Stale result' }), task({ goal: 'finished', id: 'merged', status: 'done' }),
    task({ project: 'B', status: 'blocked' })]);
  const state = store.getSnapshot(), before = structuredClone(state), saved = structuredClone(response);
  const data = boardData(state, projects, '', 'SPEC only', response);
  expect(data.rows.map(row => [row.project, row.goal, row.title])).toEqual([
    ['A', 'g', 'Unrelated live metadata'], ['A', 'finished', 'First'], ['B', 'g', 'First'],
  ]);
  expect(data.tasks.map(taskKey)).toEqual([taskKey(task()), taskKey(task({ project: 'B' }))]);
  expect(data.goals.map(goal => [goal.project, goal.id, goal.title])).toEqual([
    ['A', 'g', 'Alpha Goal'], ['A', 'finished', 'Search Goal'], ['B', 'g', 'Beta Goal'],
  ]);
  expect(state).toEqual(before); expect(response).toEqual(saved);
  expect(boardData(state, projects, 'B', 'SPEC only', response).rows.map(row => row.project)).toEqual(['B']);
  expect(boardData(state, projects, '', 'other query', response).rows).toEqual([]);
  expect(boardData(state, projects, '', 'SPEC only').rows).toEqual([]);
  expect(boardData(state, projects).rows).toHaveLength(2);
});

it('excludes closed graph predecessors from active cards while retaining graph context without a finished head', () => {
  const { store } = fixture();
  const predecessor = task({ goal: 'closed', id: 'left', status: 'blocked', closed: true, seq: 20 });
  const completed = task({ id: 'merged', status: 'done', seq: 21 });
  store.rows({ source: 'A', tasks: [task({ before: ['closed/left'] })], graph_tasks: [predecessor, completed] });
  const data = boardData(store.getSnapshot(), projects, 'A');
  expect(data.tasks.map(row => row.id)).toEqual(['t']);
  expect(data.graph_sources[0].graph_tasks.map(row => row.id)).toEqual(['left', 'merged']);
  const matched = boardData(store.getSnapshot(), projects, 'A', 'needle', result('needle', [predecessor, completed]));
  expect(matched.tasks).toEqual([]);
  expect(matched.rows.map(row => row.id)).toEqual(['left', 'merged']);
});

it('does not confuse a partial search with a confirmed empty result', () => {
  expect(searchMessage(null)).toBe(''); expect(searchMessage(result('needle', []))).toBe('');
  expect(searchMessage({ ...result('needle', []), partial: true, registry_error: 'registry',
    projects: [{ id: 'B', name: 'Beta', error: 'offline' }] })).toBe('일부 프로젝트 조회 불가: registry · Beta: offline');
});
