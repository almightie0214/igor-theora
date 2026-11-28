import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import type { ConsoleState } from '../../data/store';
import { goalLabel, taskLabel as boardTaskLabel } from '../board/model';
import { boardRows } from '../board/TaskCells';
import { taskNews } from '../chat/timeline';
import { candidateLabel } from '../compare/types';
import { inboxRows } from '../inbox/model';
import { withNames } from '../usage/UsageScreen';
import type { UsageAnalysisData } from '../usage/charts';
import { workspaceModel } from '../workspace/model';
import { taskExecutionName, taskLabel } from './labels';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

it('omits English slug fallbacks across label helpers, board rows, chat timeline, workspace, inbox, compare and usage names', () => {
  const projects = [{ id: 'A', name: 'Alpha', prefix: 'AL' }];

  expect(boardTaskLabel({ id: 'english-task-slug' })).toBe('');
  expect(boardTaskLabel({ id: 'english-task-slug', seq: 4 })).toBe('T-4');
  expect(goalLabel({ project: 'A', id: 'english-goal-slug' }, projects)).toBe('');
  expect(goalLabel({ project: 'A', id: 'english-goal-slug', seq: 2 }, projects)).toBe('AL-2');
  expect(taskLabel({ id: 'english-task-slug', title: '작업 제목' })).toBe('작업 제목');
  expect(taskLabel({ id: 'english-task-slug', title: '작업 제목' }, false)).toBe('');
  expect(taskLabel({ id: 'english-task-slug', seq: 9, title: '작업 제목' })).toBe('T-9 | 작업 제목');
  expect(taskExecutionName({
    project: 'A', project_name: 'Alpha', goal: 'english-goal-slug', id: 'english-task-slug',
    title: '작업 제목', status: 'ready',
  }, '시작', false)).toBe('Alpha · 작업 제목 · 시작');

  const rows = boardRows([{
    project: 'A', project_name: 'Alpha', goal: 'english-goal-slug', id: 'english-task-slug', status: 'ready',
  }], projects);
  expect(rows[0].title).toBe('');
  expect(rows[0].goalLabel).toBe('');

  const news = taskNews([
    { id: 'english-task-slug', goal: 'english-goal-slug', title: '완료된 일', status: 'done', updated_at: '2026-01-01T00:00:00Z' },
  ], 'A', 'english-goal-slug');
  expect(news[0].text).toBe('완료된 일 · 완료');
  expect(news[0].text).not.toContain('english-task-slug');

  expect(candidateLabel({ goal: 'english-goal-slug', id: 'english-task-slug', title: '후보 작업', touches: 1 }, 'A', projects)).toBe('후보 작업');
  expect(candidateLabel({ goal: 'english-goal-slug', id: 'english-task-slug', goal_seq: 2, seq: 5, title: '후보 작업', touches: 1 }, 'A', projects)).toBe('AL-2/T-5 | 후보 작업');

  const state: ConsoleState = {
    currentProject: 'A', currentBase: 1, cursors: {}, signals: {}, streamErrors: {}, primaryStreamError: false, visible: true, uiRestart: 0,
    sources: {
      A: {
        project: { id: 'A', name: 'Alpha' },
        goals: [{ id: 'english-goal-slug', status: 'open' }],
        tasks: [{ id: 'english-task-slug', goal: 'english-goal-slug', status: 'ready', human_questions: [{ seq: 3 }] }],
        inbox: [{ key: 'n1', kind: 'blocked', goal: 'english-goal-slug', task: 'english-task-slug', title: '막힌 작업' }],
      },
    },
  };
  const inbox = inboxRows(state, projects);
  expect(inbox[0].label).toBe('막힌 작업');
  expect(inbox[0].label).not.toContain('english-task-slug');

  const ws = workspaceModel({
    project: 'A', projects, sources: state.sources, visible: true,
    chats: { phase: 'ready', fresh: true, confirmed: true, data: { chats: [], projects } }, finished: {},
  });
  expect(ws.items[0].title).toBe('');
  expect(ws.items[0].title).not.toContain('english-goal-slug');

  const usage: UsageAnalysisData = {
    available: true, home_available: true, from: '2026-01-01T00:00:00Z', to: '2026-01-02T00:00:00Z', zone: 'UTC', by: 'goal', total: null,
    sources: projects,
    goals: {
      'A/theora-designer': { seq: 0, title: '설계 대화', reserved: true },
      'A/english-goal-slug': { seq: 2, title: '일반 목표' },
    },
    tasks: {
      'A/theora-designer/designer': { seq: 0, title: '설계 대화', reserved: true },
      'A/orphan-goal/english-task-slug': { seq: 0, title: '고아 작업' },
    },
  };
  const named = withNames(usage, projects);
  expect(named.names?.get(JSON.stringify(['goal', 'A/theora-designer']))).toBe('Alpha · 설계 대화');
  expect(named.names?.get(JSON.stringify(['task', 'A/theora-designer/designer']))).toBe('Alpha · 설계 대화');
  expect(named.names?.get(JSON.stringify(['goal', 'A/english-goal-slug']))).toBe('Alpha · AL-2 일반 목표');
  expect(named.names?.get(JSON.stringify(['task', 'A/orphan-goal/english-task-slug']))).toBe('Alpha / 고아 작업');
  expect([...(named.names?.values() ?? [])].join('\n')).not.toMatch(/theora-designer|orphan-goal|english-goal-slug|english-task-slug/);
});
