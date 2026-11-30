import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../app/language';
import { CurrentProjectContext } from '../app/navigation';
import { RoutedApp } from '../app/RoutedApp';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import { Header } from '../header/Header';
import { HeaderServices } from '../header/HeaderServices';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import { WorkspaceScreen } from '../screens/workspace/WorkspaceScreen';
import { targetKey } from '../screens/workspace/types';
import { Shell } from './Shell';

const initialWidth = window.innerWidth;

async function resizeTo(width: number) {
  await act(async () => {
    window.innerWidth = width;
    window.dispatchEvent(new Event('resize'));
  });
}

function makeFixture(options?: {
  withAttention?: boolean;
  withFinished?: boolean;
  withEndedChat?: boolean;
  path?: string;
}) {
  const withAttention = options?.withAttention ?? true;
  const withFinished = options?.withFinished ?? false;
  window.history.replaceState(null, '', options?.path ?? '/tasks?project=A');
  const calls: string[] = [];
  // A Goal chat whose Goal is no longer in B's live open Goals: it has ended.
  const endedChats = options?.withEndedChat
    ? [{ project: 'B', id: 33, title: 'Shipped chat', goal: 'G-6', goal_seq: 6, goal_title: 'Beta shipped' }] : [];
  const api = new ApiClient(async path => {
    calls.push(path);
    if (path === '/api/projects') {
      return Response.json({
        projects: [
          { id: 'A', name: 'Alpha', prefix: 'A' },
          { id: 'B', name: 'Beta', prefix: 'B' },
        ],
      });
    }
    if (path === '/api/design') {
      return Response.json({
        projects: [
          { id: 'A', name: 'Alpha', prefix: 'A' },
          { id: 'B', name: 'Beta', prefix: 'B' },
        ],
        chats: [
          { project: 'A', id: 11, title: 'Alpha design idea', pending_choice: withAttention ? 1 : 0 },
          { project: 'B', id: 22, title: 'Beta chat brainstorm' },
          ...endedChats,
        ],
      });
    }
    if (path.startsWith('/api/project-board?finished=1')) {
      return Response.json({
        goals: withFinished ? [{ id: 'G-9', seq: 9, title: 'Finished release', status: 'done' }] : [],
      });
    }
    if (path.startsWith('/api/project-done?')) {
      return Response.json({
        groups: withFinished
          ? [{ project: 'A', goal: 'G-9', activity_at: '2026-11-29T10:00:00Z' }]
          : [],
        page: 1,
        total: withFinished ? 1 : 0,
        projects: [{ id: 'A', name: 'Alpha', prefix: 'A' }],
      });
    }
    if (path.startsWith('/api/goal/')) {
      const id = path.slice('/api/goal/'.length).split('?')[0];
      const title = id === 'G-2' ? 'Alpha waiting goal' : id === 'G-8' ? 'Beta needs reply' : `Goal ${id}`;
      return Response.json({ id, title, status: 'running', spec: '', design: '', tasks: [] });
    }
    if (path.startsWith('/api/design/')) {
      const id = Number(path.slice('/api/design/'.length).split('?')[0]);
      return Response.json({ chat: { id, project: 'A', title: `Chat ${id}` }, turns: [], drafts: [] });
    }
    if (path === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      {
        project: 'A',
        current: true,
        after: 1,
        snapshot: {
          project: { name: 'Alpha' },
          goals: [
            { id: 'G-1', seq: 1, title: 'Alpha active goal', status: 'running', done: 1, total: 3 },
            ...(withAttention ? [{ id: 'G-2', seq: 2, title: 'Alpha waiting goal', status: 'running', done: 0, total: 2 }] : []),
          ],
          tasks: withAttention
            ? [{ id: 'T-5', goal: 'G-2', title: 'Hidden task', status: 'paused', human_questions: [{ seq: 1 }] }]
            : [],
          finished: { rev: 'f1', goals: withFinished ? 1 : 0 },
        },
      },
      {
        project: 'B',
        after: 1,
        snapshot: {
          project: { name: 'Beta' },
          goals: [
            { id: 'G-7', seq: 7, title: 'Beta billing cleanup', status: 'running', done: 2, total: 4 },
            ...(withAttention ? [{ id: 'G-8', seq: 8, title: 'Beta needs reply', status: 'blocked', done: 0, total: 1 }] : []),
          ],
          inbox: withAttention ? [{ kind: 'failure_choice', goal: 'G-8', key: 'f-b8' }] : [],
        },
      },
    ],
  });
  return { store, calls };
}

function mountShell(store: ConsoleStore, extraMain?: React.ReactNode, header?: React.ReactNode) {
  return render(
    <ConsoleDataProvider store={store}>
      <CurrentProjectContext value="A">
        <HeaderServices>
          <Shell header={header}>
            <main>
              <h1>Workspace</h1>
              {extraMain}
            </main>
          </Shell>
        </HeaderServices>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
}

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(async () => {
  document.querySelectorAll('[data-astryx-live-region]').forEach(node => node.remove());
  localStorage.clear();
  window.history.replaceState(null, '', '/');
  await resizeTo(initialWidth);
});

it('opens on Ctrl+K outside editable fields and ignores Ctrl+K while an input, textarea, or contenteditable is focused', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store } = makeFixture();
  mountShell(store, (
    <>
      <label>Text field<input type="text" /></label>
      <label>Notes<textarea /></label>
      <div role="textbox" contentEditable suppressContentEditableWarning aria-label="Editable block" />
      <button type="button">Page action</button>
    </>
  ));

  const textInput = screen.getByRole('textbox', { name: 'Text field' });
  textInput.focus();
  await user.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();

  const notes = screen.getByRole('textbox', { name: 'Notes' });
  notes.focus();
  await user.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();

  const editable = screen.getByRole('textbox', { name: 'Editable block' });
  editable.focus();
  await user.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();

  const pageAction = screen.getByRole('button', { name: 'Page action' });
  pageAction.focus();
  await user.keyboard('{Control>}k{/Control}');
  const dialog = await screen.findByRole('dialog', { name: '찾기' });
  expect(dialog).toBeTruthy();

  // Esc restores focus to the prior focused page button when opened via Ctrl+K from it.
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(document.activeElement).toBe(pageAction);
});

it('finds another project Goal by number while project A is selected, navigates on Enter, and sends zero API requests while typing', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/tasks?project=A', withFinished: true });
  mountShell(store);

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const findButton = within(nav).getByRole('button', { name: '찾기' });
  // Wait for initial summary/finished reads to settle before counting search-time API calls.
  await waitFor(() => expect(calls.includes('/api/design')).toBe(true));
  await waitFor(() => expect(calls.some(path => path.startsWith('/api/project-done?'))).toBe(true));
  const beforeCalls = calls.length;

  await user.click(findButton);
  const dialog = await screen.findByRole('dialog', { name: '찾기' });
  const combobox = within(dialog).getByRole('combobox', { name: '찾기' });

  // Verify already-loaded finished Goal and another project's chat are searchable with project & group metadata.
  await user.type(combobox, 'Finished release');
  const finishedOption = await within(dialog).findByRole('option', { name: /A-9.*Finished release/ });
  expect(finishedOption.textContent).toContain('Alpha · 최근 끝남');

  await user.clear(combobox);
  await user.type(combobox, 'Beta chat');
  const chatOption = await within(dialog).findByRole('option', { name: /Beta chat brainstorm/ });
  expect(chatOption.textContent).toContain('Beta · 설계 중');

  // Task numbers must not be searched (Design §10).
  await user.clear(combobox);
  await user.type(combobox, 'T-5');
  expect(await within(dialog).findByText('일치하는 항목이 없습니다.')).toBeTruthy();

  // Typing project B's Goal number while ?project=A is active finds B's Goal and Enter opens its Goal URL.
  await user.clear(combobox);
  await user.type(combobox, 'B-7');
  const goalOption = await within(dialog).findByRole('option', { name: /B-7.*Beta billing cleanup/ });
  expect(goalOption.textContent).toContain('Beta · 진행 중');
  expect(calls).toHaveLength(beforeCalls);

  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(location.pathname + location.search).toBe('/goal/G-7?project=A&source=B');
  expect(calls).toHaveLength(beforeCalls);
});

it('finds an ended Goal chat of a project with read live data under 최근 끝남, not 미확인, and opens its Goal on Enter', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/tasks?project=A', withEndedChat: true });
  mountShell(store);
  await waitFor(() => expect(calls.includes('/api/design')).toBe(true));

  await user.click(within(screen.getByRole('navigation', { name: '탐색' })).getByRole('button', { name: '찾기' }));
  const dialog = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(dialog).getByRole('combobox', { name: '찾기' }), 'B-6');
  const option = await within(dialog).findByRole('option', { name: /B-6.*Beta shipped/ });
  expect(option.textContent).toContain('Beta · 최근 끝남');
  expect(option.textContent).not.toContain('미확인');

  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(location.pathname + location.search).toBe('/goal/G-6?project=A&source=B');
});

it('cycles through all attention items in order and wraps from the last back to the first, and starts a new Goal chat', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/tasks?project=A', withAttention: true });
  mountShell(store);
  await waitFor(() => expect(calls.includes('/api/design')).toBe(true));

  const chooseAction = async (query: string) => {
    await user.click(within(screen.getByRole('navigation', { name: '탐색' })).getByRole('button', { name: '찾기' }));
    const dialog = await screen.findByRole('dialog', { name: '찾기' });
    const combobox = within(dialog).getByRole('combobox', { name: '찾기' });
    await user.type(combobox, query);
    await within(dialog).findByRole('option', { name: new RegExp(query) });
    await user.keyboard('{Enter}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  };

  // model.attention order: A/G-2 (human_question), A/chat-11 (pending_choice), B/G-8 (failure_choice).
  await chooseAction('다음 답이 필요한 것으로 이동');
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');

  await chooseAction('다음 답이 필요한 것으로 이동');
  expect(location.pathname + location.search).toBe('/design/11?project=A');

  await chooseAction('다음 답이 필요한 것으로 이동');
  expect(location.pathname + location.search).toBe('/goal/G-8?project=A&source=B');

  // Wrap around from last attention item back to first.
  await chooseAction('다음 답이 필요한 것으로 이동');
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');

  // Start new Goal chat respects selected project.
  await chooseAction('새 Goal 대화 시작');
  expect(location.pathname + location.search).toBe('/design?project=A');
});

it('navigates to screen destinations including /settings and hides next-attention action when nothing awaits an answer', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/?project=A', withAttention: false });
  mountShell(store);
  await waitFor(() => expect(calls.includes('/api/design')).toBe(true));

  await user.click(within(screen.getByRole('navigation', { name: '탐색' })).getByRole('button', { name: '찾기' }));
  const dialog = await screen.findByRole('dialog', { name: '찾기' });
  expect(within(dialog).queryByRole('option', { name: /다음 답이 필요한 것으로 이동/ })).toBeNull();
  for (const label of ['받은편지함', 'Task', '사용량', '프로젝트', '비교', '설정']) {
    expect(within(dialog).getByRole('option', { name: new RegExp(label) })).toBeTruthy();
  }

  const combobox = within(dialog).getByRole('combobox', { name: '찾기' });
  await user.type(combobox, '설정');
  await within(dialog).findByRole('option', { name: /설정/ });
  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(location.pathname).toBe('/settings');
});

it('restores focus to the find button on Escape in expanded, collapsed, body Ctrl+K, and mobile drawer flows', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store } = makeFixture();
  mountShell(store);

  // 1. Opened by clicking expanded sidebar find button -> Escape returns focus to it.
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const findButton = within(nav).getByRole('button', { name: '찾기' });
  await user.click(findButton);
  await screen.findByRole('dialog', { name: '찾기' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(document.activeElement).toBe(findButton);

  // 2. Opened via Ctrl+K while focus rests on document.body -> Escape falls back to find button.
  findButton.blur();
  expect(document.activeElement).toBe(document.body);
  fireEvent.keyDown(document.body, { key: 'k', ctrlKey: true });
  await screen.findByRole('dialog', { name: '찾기' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(document.activeElement).toBe(findButton);

  // 3. Collapsed rail icon button opens palette and restores focus to itself on Escape.
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  const collapsedFind = within(nav).getByRole('button', { name: '찾기 (Ctrl+K)' });
  await user.click(collapsedFind);
  await screen.findByRole('dialog', { name: '찾기' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(document.activeElement).toBe(collapsedFind);

  // 4. Mobile drawer: clicking find synchronously closes drawer and Escape restores focus to 탐색 열기.
  await resizeTo(390);
  const toggle = screen.getByRole('button', { name: '탐색 열기' });
  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  expect(drawer.open).toBe(true);
  await user.click(within(drawer).getByRole('button', { name: '찾기' }));
  expect(drawer.open).toBe(false);
  await screen.findByRole('dialog', { name: '찾기' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  expect(document.activeElement).toBe(toggle);
});

it('separates Ctrl+K global find from / list search on list screens and ignores both while editing', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store } = makeFixture({ path: '/tasks?project=A' });
  mountShell(store, <label>Draft<input type="text" /></label>, <Header />);

  const draft = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  const listSearch = within(document.querySelector<HTMLElement>('.header-list-bar')!).getByRole('searchbox', { name: '검색' }) as HTMLInputElement;

  // Inside an input, neither Ctrl+K nor / steals focus or opens a dialog.
  draft.focus();
  await user.type(draft, 'a/b');
  expect(draft.value).toBe('a/b');
  expect(document.activeElement).toBe(draft);
  await user.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();
  expect(document.activeElement).toBe(draft);

  // Outside an input on /tasks, / focuses only the list search and Ctrl+K opens only the command palette.
  draft.blur();
  await user.keyboard('/');
  expect(document.activeElement).toBe(listSearch);
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();

  listSearch.blur();
  await user.keyboard('{Control>}k{/Control}');
  expect(await screen.findByRole('dialog', { name: '찾기' })).toBeTruthy();
  expect(document.activeElement).not.toBe(listSearch);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
});

async function runNextAttention(user: ReturnType<typeof userEvent.setup>) {
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  fireEvent.keyDown(document.body, { key: 'k', ctrlKey: true });
  const dialog = await screen.findByRole('dialog', { name: '찾기' });
  const combobox = within(dialog).getByRole('combobox', { name: '찾기' });
  await user.type(combobox, '다음 답이 필요한 것으로 이동');
  await within(dialog).findByRole('option', { name: /다음 답이 필요한 것으로 이동/ });
  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
}

function mountWorkspaceApp(store: ConsoleStore) {
  const routes = [
    {
      name: 'workspace',
      paths: ['/', '/design', /^\/goal\/[^/]+$/, /^\/design\/\d+$/, /^\/task\/[^/]+\/[^/]+$/],
      when: (address: { list?: string }) => !address.list,
      Screen: WorkspaceScreen,
    },
    { name: 'tasks', paths: ['/tasks', '/done', '/decisions'], Screen: () => <main><h1>List</h1></main> },
  ];
  return render(
    <ConsoleDataProvider store={store}>
      <CurrentProjectContext value="A">
        <ExecutionProvider>
          <RoutedApp routes={routes} />
        </ExecutionProvider>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
}

it('uses live WorkspaceScreen PC root default selection and saved last-goal for next attention', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();

  // 1. PC root default selection shows A/G-2 -> next attention advances to A/chat-11 (not A/G-2).
  const first = makeFixture({ path: '/?project=A', withAttention: true });
  const view1 = mountWorkspaceApp(first.store);
  await waitFor(() => expect(first.calls.includes('/api/design')).toBe(true));
  await screen.findByRole('heading', { name: 'Alpha waiting goal' });
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/design/11?project=A');
  view1.unmount();

  // 2. PC root with saved last-goal pointing to the last attention item wraps back to the first.
  const wrapApi = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'A' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'A' }], chats: [] });
    if (path.startsWith('/api/goal/')) {
      const id = path.slice('/api/goal/'.length).split('?')[0];
      return Response.json({ id, title: id === 'G-3' ? 'Alpha last waiting' : 'Alpha first waiting', status: 'running', spec: '', design: '', tasks: [] });
    }
    if (path === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const wrapStore = new ConsoleStore(wrapApi);
  wrapStore.setVisible(true);
  wrapStore.base({
    sources: [{
      project: 'A',
      current: true,
      after: 1,
      snapshot: {
        project: { name: 'Alpha' },
        goals: [
          { id: 'G-2', seq: 2, title: 'Alpha first waiting', status: 'running', done: 0, total: 1 },
          { id: 'G-3', seq: 3, title: 'Alpha last waiting', status: 'blocked', done: 0, total: 1 },
        ],
        inbox: [
          { kind: 'failure_choice', goal: 'G-2', key: 'f-a2' },
          { kind: 'failure_choice', goal: 'G-3', key: 'f-a3' },
        ],
      },
    }],
  });
  localStorage.setItem('workspace:last-goal:A', targetKey({ project: 'A', kind: 'goal', goal: 'G-3' }));
  window.history.replaceState(null, '', '/?project=A');
  const view2 = mountWorkspaceApp(wrapStore);
  await screen.findByRole('heading', { name: 'Alpha last waiting' });
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');
  view2.unmount();
});

it('respects WorkspaceScreen list-intent and resize-latched selection for next attention', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();

  // 1. PC root with list-intent (theoraWorkspaceList: true) displays list, so next attention starts at A/G-2.
  const third = makeFixture({ path: '/?project=A', withAttention: true });
  window.history.replaceState({ theoraWorkspaceList: true }, '', '/?project=A');
  const view3 = mountWorkspaceApp(third.store);
  await waitFor(() => expect(third.calls.includes('/api/design')).toBe(true));
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');
  view3.unmount();

  // 2. PC root opens default A/G-2, then resizes to phone (390px) while keeping A/G-2 -> next advances to A/chat-11.
  await resizeTo(1440);
  const fourth = makeFixture({ path: '/?project=A', withAttention: true });
  const view4 = mountWorkspaceApp(fourth.store);
  await waitFor(() => expect(fourth.calls.includes('/api/design')).toBe(true));
  await screen.findByRole('heading', { name: 'Alpha waiting goal' });
  await resizeTo(390);
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/design/11?project=A');
  view4.unmount();

  // 3. Phone root opens list mode, then resizes to PC (1440px) while keeping list mode -> next starts at A/G-2.
  await resizeTo(390);
  const fifth = makeFixture({ path: '/?project=A', withAttention: true });
  const view5 = mountWorkspaceApp(fifth.store);
  await waitFor(() => expect(fifth.calls.includes('/api/design')).toBe(true));
  await resizeTo(1440);
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');
  view5.unmount();
});

it('recognizes Task details opened from /tasks, /done, and /decisions and wraps from last attention item to first', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/task/G-2/T-5?project=A&source=A&from=tasks', withAttention: true });
  mountShell(store);
  await waitFor(() => expect(calls.includes('/api/design')).toBe(true));

  // from=tasks on first attention Goal A/G-2 -> advances to A/chat-11.
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/design/11?project=A');

  // from=done on first attention Goal A/G-2 -> advances to A/chat-11.
  await act(async () => {
    window.history.pushState(null, '', '/task/G-2/T-5?project=A&source=A&from=done');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/design/11?project=A');

  // from=decisions on last attention Goal B/G-8 -> wraps around to first attention Goal A/G-2.
  await act(async () => {
    window.history.pushState(null, '', '/task/G-8/T-9?project=A&source=B&from=decisions');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');

  // Plain list screen (/tasks without taskId) has no selected Goal -> starts at A/G-2.
  await act(async () => {
    window.history.pushState(null, '', '/tasks?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await runNextAttention(user);
  expect(location.pathname + location.search).toBe('/goal/G-2?project=A');
});

it('keeps already-loaded finished Goals searchable after collapsing the project, switching project scope, or opening Find from the mobile drawer', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();
  const { store, calls } = makeFixture({ path: '/', withFinished: true, withAttention: false });
  const mounted = mountShell(store);

  const finishedCallsFor = (project: string) => calls.filter(path =>
    (path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'))
    && path.includes(`project=${project}`),
  );
  // Wait for expanded running project A to finish loading its finished Goal (G-9, no linked chat).
  await waitFor(() => expect(finishedCallsFor('A')).toHaveLength(2));
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  // 1. Collapse project A -> A's finished Goal remains searchable in Find with zero new reads for A.
  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 1/ });
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  await user.click(toggleA);
  expect(toggleA.getAttribute('aria-expanded')).toBe('false');
  const afterCollapseCalls = calls.length;

  await user.click(within(nav).getByRole('button', { name: '찾기' }));
  let dialog = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(dialog).getByRole('combobox', { name: '찾기' }), 'A-9');
  const collapsedMatch = await within(dialog).findByRole('option', { name: /A-9.*Finished release/ });
  expect(collapsedMatch.textContent).toContain('Alpha · 최근 끝남');
  expect(calls).toHaveLength(afterCollapseCalls);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());

  // 2. Switch project scope to B (?project=B) -> A's already-loaded finished Goal stays searchable with zero new reads for A.
  await act(async () => {
    window.history.pushState(null, '', '/tasks?project=B');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  const beforeProjectBFind = finishedCallsFor('A').length;
  await user.click(within(nav).getByRole('button', { name: '찾기' }));
  dialog = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(dialog).getByRole('combobox', { name: '찾기' }), 'A-9');
  const switchedMatch = await within(dialog).findByRole('option', { name: /A-9.*Finished release/ });
  expect(switchedMatch.textContent).toContain('Alpha · 최근 끝남');
  expect(finishedCallsFor('A')).toHaveLength(beforeProjectBFind);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  mounted.unmount();

  // 3. Phone /tasks: open drawer so A loads finished Goals, then click Find (which closes the drawer and unmounts the list).
  localStorage.clear();
  await resizeTo(390);
  const phone = makeFixture({ path: '/tasks?project=A', withFinished: true, withAttention: false });
  mountShell(phone.store);
  const phoneFinishedA = () => phone.calls.filter(path =>
    (path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'))
    && path.includes('project=A'),
  );
  // Before opening drawer on /tasks, no list consumer is mounted -> 0 finished reads.
  expect(phoneFinishedA()).toHaveLength(0);

  await user.click(screen.getByRole('button', { name: '탐색 열기' }));
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  await waitFor(() => expect(phoneFinishedA()).toHaveLength(2));
  const beforePhoneFind = phone.calls.length;

  await user.click(within(drawer).getByRole('button', { name: '찾기' }));
  expect(drawer.open).toBe(false);
  const phoneDialog = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(phoneDialog).getByRole('combobox', { name: '찾기' }), 'A-9');
  const phoneMatch = await within(phoneDialog).findByRole('option', { name: /A-9.*Finished release/ });
  expect(phoneMatch.textContent).toContain('Alpha · 최근 끝남');
  expect(phone.calls).toHaveLength(beforePhoneFind);
});

it('opens Goal 추가 dialog from the command palette only when a store is mounted and restores focus to the find button on close', async () => {
  await resizeTo(1440);
  const user = userEvent.setup();

  // Without ConsoleDataProvider, Goal 추가 action is omitted.
  const withoutStore = render(<Shell><main /></Shell>);
  const noStoreNav = screen.getByRole('navigation', { name: '탐색' });
  await user.click(within(noStoreNav).getByRole('button', { name: '찾기' }));
  const noStoreDialog = await screen.findByRole('dialog', { name: '찾기' });
  expect(within(noStoreDialog).queryByRole('option', { name: /Goal 추가/ })).toBeNull();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
  withoutStore.unmount();

  // With ConsoleDataProvider, picking Goal 추가 opens the dialog and Escape returns focus to the find button.
  const { store } = makeFixture();
  mountShell(store);
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const findButton = within(nav).getByRole('button', { name: '찾기' });
  await user.click(findButton);
  const palette = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(palette).getByRole('combobox', { name: '찾기' }), 'Goal 추가');
  await within(palette).findByRole('option', { name: /Goal 추가/ });
  await user.keyboard('{Enter}');
  await screen.findByRole('dialog', { name: 'Goal 추가' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());
  expect(document.activeElement).toBe(findButton);
});
