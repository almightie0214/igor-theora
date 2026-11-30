import { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { SideNav } from '@astryxdesign/core/SideNav';
import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../styles/tokens.css';
import '../../styles/astryx-tokens.css';
import '../../styles/base.css';
import { AstryxRoot } from '../../app/AstryxRoot';
import { applyLanguage } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { GoalList } from './GoalList';
import { WorkspaceSummaryProvider } from './summary';
import { targetKey } from './types';
import type { WorkspaceItem, WorkspaceModel } from './types';
import './workspace.css';

const projects = [
  { id: 'A', name: 'Alpha', prefix: 'AL' },
  { id: 'B', name: 'Beta', prefix: 'BT' },
];

const fixtureItems = {
  waitingGoal: {
    key: targetKey({ project: 'A', kind: 'goal', goal: 'G-1' }),
    target: { project: 'A', kind: 'goal', goal: 'G-1' },
    title: '답 대기 Goal',
    seq: 1,
    status: 'open',
    progress: { done: 1, total: 3 },
    fresh: true,
    reasons: ['human_question'],
    notices: [{ kind: 'human_question', key: 'q-1', goal: 'G-1', title: '답 대기 Goal' }],
  },
  blockedGoal: {
    key: targetKey({ project: 'A', kind: 'goal', goal: 'G-2' }),
    target: { project: 'A', kind: 'goal', goal: 'G-2' },
    title: '막힘 Goal',
    seq: 2,
    status: 'blocked',
    progress: { done: 0, total: 2 },
    fresh: true,
    reasons: ['failure_choice'],
    notices: [{ kind: 'failure_choice', key: 'f-2', goal: 'G-2', title: '막힘 Goal' }],
  },
  errorChat: {
    key: targetKey({ project: 'B', kind: 'chat', chat: 31 }),
    target: { project: 'B', kind: 'chat', chat: 31 },
    title: '오류 대화',
    chat: { id: 31, project: 'B', title: '오류 대화', error: 'turn failed', unread_answers: 2 },
    fresh: true,
    reasons: ['design_ask'],
    notices: [{ kind: 'design_ask', key: 'd-31', chat: 31, ask: 'draft', title: '오류 대화' }],
  },
  answeringChat: {
    key: targetKey({ project: 'B', kind: 'chat', chat: 32 }),
    target: { project: 'B', kind: 'chat', chat: 32 },
    title: '답하는 중 대화',
    chat: { id: 32, project: 'B', title: '답하는 중 대화', running: true },
    fresh: true,
    reasons: ['design_ready'],
    notices: [{ kind: 'design_ready', key: 'd-32', chat: 32, title: '답하는 중 대화' }],
  },
  runningGoal: {
    key: targetKey({ project: 'A', kind: 'goal', goal: 'G-3' }),
    target: { project: 'A', kind: 'goal', goal: 'G-3' },
    title: '실행 중 Goal',
    seq: 3,
    goal: { id: 'G-3', seq: 3, title: '실행 중 Goal', status: 'running', done: 2, total: 5 },
    status: 'running',
    progress: { done: 2, total: 5 },
    fresh: true,
    reasons: [],
    notices: [],
  },
  pendingGoal: {
    key: targetKey({ project: 'A', kind: 'goal', goal: 'G-4' }),
    target: { project: 'A', kind: 'goal', goal: 'G-4' },
    title: '대기 Goal',
    seq: 4,
    goal: { id: 'G-4', seq: 4, title: '대기 Goal', status: 'pending', done: 0, total: 3 },
    status: 'pending',
    progress: { done: 0, total: 3 },
    fresh: true,
    reasons: [],
    notices: [],
  },
  betaPendingGoal: {
    key: targetKey({ project: 'B', kind: 'goal', goal: 'G-5' }),
    target: { project: 'B', kind: 'goal', goal: 'G-5' },
    title: 'Beta 대기 Goal',
    seq: 5,
    goal: { id: 'G-5', seq: 5, title: 'Beta 대기 Goal', status: 'pending', done: 0, total: 1 },
    status: 'pending',
    progress: { done: 0, total: 1 },
    fresh: true,
    reasons: [],
    notices: [],
  },
  unknownGoal: {
    key: targetKey({ project: 'A', kind: 'goal', goal: 'G-9' }),
    target: { project: 'A', kind: 'goal', goal: 'G-9' },
    title: '미확인 Goal',
    seq: 9,
    fresh: false,
    reasons: [],
    notices: [],
  },
} satisfies Record<string, WorkspaceItem>;

const model: WorkspaceModel = {
  chats: { phase: 'ready', fresh: true, confirmed: true, data: { chats: [], projects } },
  items: Object.values(fixtureItems),
  attention: [fixtureItems.waitingGoal, fixtureItems.blockedGoal, fixtureItems.errorChat, fixtureItems.answeringChat],
  active: [fixtureItems.runningGoal, fixtureItems.pendingGoal, fixtureItems.betaPendingGoal],
  designing: [],
  recent: [],
  unknownRecent: [],
  unresolved: [fixtureItems.unknownGoal],
  endedUnread: [],
  attentionCount: 4,
  attentionComplete: true,
  loading: false,
  failed: false,
  failureDetail: '',
  projects,
  coverage: [
    { project: 'A', snapshot: true, chats: true, finishedGoals: 0 },
    { project: 'B', snapshot: true, chats: true, finishedGoals: 0 },
  ],
  history: { href: '/done', ranges: [] },
};

function SideRowsHost() {
  const [selected, setSelected] = useState(fixtureItems.runningGoal.key);
  return (
    <AstryxRoot>
      <SideNav aria-label="탐색">
        <div role="region" aria-label="Goal 목록">
          <GoalList
            model={model}
            project=""
            current={selected}
            select={item => setSelected(item.key)}
          />
        </div>
      </SideNav>
    </AstryxRoot>
  );
}

/** Real GoalList inside Astryx Theme + SideNav with real app CSS order for Chromium measurements. */
export async function mountSideRowsFixture() {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])),
  });
  document.documentElement.dataset.palette = 'light';
  document.documentElement.dataset.scheme = 'light';
  document.documentElement.dataset.theme = 'light';
  localStorage.clear();

  const api = new ApiClient(async path => {
    if (path.startsWith('/api/design')) return Response.json({ chats: [], projects });
    if (path.startsWith('/api/project-board')) return Response.json({ goals: [] });
    if (path.startsWith('/api/project-done')) return Response.json({ groups: [], page: 1, total: 0, projects });
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.base({
    sources: [
      {
        project: 'A',
        current: true,
        after: 1,
        snapshot: {
          project: projects[0],
          goals: [fixtureItems.runningGoal.goal!, fixtureItems.pendingGoal.goal!],
          tasks: [],
          finished: { rev: 'empty', goals: 0 },
        },
      },
      {
        project: 'B',
        after: 1,
        snapshot: {
          project: projects[1],
          goals: [fixtureItems.betaPendingGoal.goal!],
          tasks: [],
          finished: { rev: 'empty', goals: 0 },
        },
      },
    ],
  });
  store.setVisible(true);

  createRoot(document.getElementById('root')!).render(
    <ConsoleDataProvider store={store}>
      <WorkspaceSummaryProvider projects={projects}>
        <SideRowsHost />
      </WorkspaceSummaryProvider>
    </ConsoleDataProvider>,
  );
}
