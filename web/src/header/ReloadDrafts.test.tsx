import { useState } from 'react';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readAddress } from '../app/address';
import { CurrentProjectContext } from '../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import { ProfileSettings } from '../screens/assistant/ProfileSettings';
import { PendingChoiceCard } from '../screens/chat/choice';
import { ComposeProvider } from '../screens/chat/compose/ComposeProvider';
import { ComposeStorageContext } from '../screens/chat/compose/storage';
import type { ComposeStorage, Draft } from '../screens/chat/compose/storage';
import { ChatActionDialog } from '../screens/chat/contents/ChatActionDialog';
import { CreateComparison } from '../screens/compare/CreateComparison';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import { TaskCompose } from '../screens/detail/TaskCompose';
import type { TaskRow } from '../screens/detail/useTaskDetail';
import { FolderPickerDialog } from '../screens/folder-picker';
import { GestureEditor } from '../screens/gestures/GestureEditor';
import { GestureServices } from '../screens/gestures/GestureServices';
import { GesturePreferences } from '../screens/gestures/preferences';
import { RetroStart } from '../screens/inbox/RetroStart';
import { ProjectDialog } from '../screens/projects/ProjectDialog';
import { SettingsScreen } from '../screens/settings/SettingsScreen';
import { ThemeEditor } from '../screens/theme/ThemeEditor';
import { ThemeServices } from '../screens/theme/ThemeServices';
import type { ThemeStorage } from '../screens/theme/ThemeServices';
import themeSection from '../screens/theme/settings';
import { ProgressPane } from '../screens/workspace/ProgressPane';
import { GoalImportDialog } from '../screens/workspace/GoalImport';
import { WorkspaceScreen } from '../screens/workspace/WorkspaceScreen';
import { WorkspaceSummaryProvider } from '../screens/workspace/summary';
import { Shell } from '../shell/Shell';
import { Header } from './Header';
import { HeaderServices } from './HeaderServices';
import { ReloadActivity, ReloadBoundary } from './ReloadBoundary';

function makeStore(fetchImpl?: (input: RequestInfo | URL) => Promise<Response>) {
  const store = new ConsoleStore(new ApiClient(fetchImpl ?? (async () => new Response('{}', {
    headers: { 'Content-Type': 'application/json' },
  }))));
  store.setVisible(true);
  return store;
}

function pushPage(store: ConsoleStore, page: string) {
  act(() => {
    store.base({
      sources: [{
        project: 'p1',
        current: true,
        after: 1,
        snapshot: {
          project: { id: 'p1', name: 'Project 1' },
          engine: { ui_revision: `rev-${page}`, ui_page: page, ui_style: 'style-1' },
        },
      }],
    });
  });
}

function mountBoundary(children: ReactNode, store = makeStore()) {
  let reloads = 0;
  const view = render(
    <ConsoleDataProvider store={store}>
      <ReloadBoundary reload={() => { reloads++; }}>{children}</ReloadBoundary>
    </ConsoleDataProvider>,
  );
  pushPage(store, 'page-1');
  return { ...view, store, reloads: () => reloads };
}

it('protects GoalImportDialog portal controlled JSON draft on ui_page change and retains value, selection, and focus on cancel', async () => {
  const user = userEvent.setup();
  const { store, reloads } = mountBoundary(<GoalImportDialog project="p1" isOpen onOpenChange={() => {}} />);
  const field = await screen.findByLabelText('Goal JSON') as HTMLTextAreaElement;
  const boundaryRoot = document.querySelector('.header-reload-boundary') as HTMLElement;
  expect(boundaryRoot.contains(field)).toBe(false);

  fireEvent.change(field, { target: { value: '{"id":"unsaved-card"}' } });
  field.focus();
  field.setSelectionRange(2, 8, 'forward');
  expect(field.value).toBe('{"id":"unsaved-card"}');
  expect(field.defaultValue).toBe('{"id":"unsaved-card"}');
  expect(document.activeElement).toBe(field);

  pushPage(store, 'page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads()).toBe(0);

  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());
  expect(reloads()).toBe(0);
  expect(field.isConnected).toBe(true);
  expect(field.value).toBe('{"id":"unsaved-card"}');
  expect([field.selectionStart, field.selectionEnd]).toEqual([2, 8]);
  expect(document.activeElement).toBe(field);

  pushPage(store, 'page-3');
  const confirmAgain = await screen.findByRole('dialog', { name: '새로고침' });
  await user.click(within(confirmAgain).getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(reloads()).toBe(1));
});

it('reloads directly when GoalImportDialog has no unsaved edits', async () => {
  const { store, reloads } = mountBoundary(<GoalImportDialog project="p1" isOpen onOpenChange={() => {}} />);
  await screen.findByLabelText('Goal JSON');
  pushPage(store, 'page-2');
  await waitFor(() => expect(reloads()).toBe(1));
});

it('protects TaskCompose and GoalActions OwnedDrafts including Activity-hidden drafts', async () => {
  const user = userEvent.setup();
  const task: TaskRow = {
    project: 'p1', goal: 'g1', id: 't1', title: 'Task 1', status: 'blocked',
    human_questions: [], pending_inputs: [],
  };
  function Switchable() {
    const [hidden, setHidden] = useState(false);
    return <>
      <button type="button" onClick={() => setHidden(value => !value)}>toggle-activity</button>
      <ReloadActivity mode={hidden ? 'hidden' : 'visible'}>
        <TaskCompose task={task} />
      </ReloadActivity>
    </>;
  }
  const first = mountBoundary(<Switchable />);
  const field = screen.getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(field, 'keep my answer');
  await user.click(screen.getByRole('button', { name: 'toggle-activity' }));

  pushPage(first.store, 'page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(first.reloads()).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await user.click(screen.getByRole('button', { name: 'toggle-activity' }));
  expect((screen.getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement).value).toBe('keep my answer');
  first.unmount();

  let secondReloads = 0;
  const secondStore = makeStore(async input => {
    const url = new URL(String(input), 'http://local');
    if (url.pathname === '/api/projects') return Response.json({ projects: [{ id: 'p1', name: 'Project 1' }] });
    if (url.pathname === '/api/design') return Response.json({ chats: [], projects: [{ id: 'p1' }] });
    if (url.pathname === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const target = { kind: 'goal' as const, project: 'p1', goal: 'g1' };
  const second = render(
    <ConsoleDataProvider store={secondStore}>
      <ExecutionProvider>
        <HeaderServices reload={() => { secondReloads++; }}>
          <Shell header={<Header />}>
            <ProgressPane
              target={target}
              projects={[{ id: 'p1', prefix: '' }]}
              item={{ key: 'goal:p1/g1', target, title: 'Goal 1', status: 'active', fresh: true, reasons: [], notices: [], goal: { id: 'g1', title: 'Goal 1', status: 'active' } }}
              goalTasks={{ read: { data: undefined, loading: false, refreshing: false, stale: false, error: undefined }, tasks: [], retry: () => {} }}
              onChat={() => {}}
              active
            />
          </Shell>
        </HeaderServices>
      </ExecutionProvider>
    </ConsoleDataProvider>,
  );
  pushPage(secondStore, 'page-1');
  await user.click(screen.getByRole('button', { name: 'Goal 메뉴' }));
  await user.click(await screen.findByRole('menuitem', { name: 'Goal 닫기' }));
  const reason = await screen.findByRole('textbox', { name: 'Goal 닫기 사유' });
  await user.type(reason, 'close reason draft');
  pushPage(secondStore, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(secondReloads).toBe(0);
  second.unmount();
});

it('protects ProjectDialog edits in portal and unregisters on close', async () => {
  const user = userEvent.setup();
  function Host() {
    const [open, setOpen] = useState(true);
    return open ? <ProjectDialog edit={{ kind: 'rename', project: { id: 'p1', name: 'Alpha', path: '/a', prefix: 'A' } }}
      onClose={() => setOpen(false)} onSuccess={() => {}} /> : null;
  }
  const { store, reloads } = mountBoundary(<Host />);
  const input = await screen.findByLabelText('이름') as HTMLInputElement;
  await user.type(input, '-edited');
  pushPage(store, 'page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads()).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  await user.click(screen.getByRole('button', { name: '취소' }));
  pushPage(store, 'page-3');
  await waitFor(() => expect(reloads()).toBe(1));
});

it('protects ChatActionDialog scope edits on ui_page change', async () => {
  const user = userEvent.setup();
  const { store, reloads } = mountBoundary(
    <ChatActionDialog
      pending={{ id: 1, kind: 'scope', source: 'p1', chat: { id: 7, project: 'p1', title: 'Chat', mode: 'sandbox', folders: ['/work'] } }}
      onClose={() => {}}
    />,
  );
  const folders = await screen.findByLabelText('작업 폴더 (한 줄에 하나)') as HTMLTextAreaElement;
  await user.type(folders, '\n/extra');
  pushPage(store, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads()).toBe(0);
});

it('protects FolderPickerDialog new folder name draft on ui_page change', async () => {
  const user = userEvent.setup();
  const store = makeStore(async () => new Response(JSON.stringify({
    path: '/root',
    parent: '',
    folders: [],
  }), { headers: { 'Content-Type': 'application/json' } }));
  const { reloads } = mountBoundary(
    <FolderPickerDialog isOpen onOpenChange={() => {}} initialPath="/root" onPick={() => {}} />,
    store,
  );
  const newButton = await screen.findByRole('button', { name: '새 폴더' });
  await waitFor(() => expect(newButton.hasAttribute('disabled')).toBe(false));
  await user.click(newButton);
  const input = await screen.findByLabelText('새 폴더 이름') as HTMLInputElement;
  await user.type(input, 'new-sub');
  pushPage(store, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads()).toBe(0);
});

it('protects PendingChoiceCard in-memory selection and GestureEditor / RetroStart modal drafts', async () => {
  const user = userEvent.setup();
  const choice = mountBoundary(
    <PendingChoiceCard
      chatId={5}
      project="p1"
      turn={{ id: 9, text: '' }}
      decision={{
        kind: 'choice',
        questions: [{
          title: 'Pick one',
          options: [{ id: 'opt1', label: 'Option A' }, { id: 'opt2', label: 'Option B' }],
        }],
      }}
    />,
  );
  await user.click(screen.getByRole('radio', { name: /Option A/ }));
  pushPage(choice.store, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(choice.reloads()).toBe(0);
  choice.unmount();

  const prefs = new GesturePreferences(false);
  const gesture = mountBoundary(
    <GestureServices preferences={prefs}>
      <GestureEditor close={() => {}} />
    </GestureServices>,
  );
  await user.click(await screen.findByRole('button', { name: '오른쪽 방향 추가' }));
  pushPage(gesture.store, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(gesture.reloads()).toBe(0);
  gesture.unmount();

  const retroStore = makeStore(async () => new Response(JSON.stringify({
    models_shown: ['openai:gpt-5', 'anthropic:claude-sonnet'],
    models: {
      openai: [{ id: 'gpt-5', reasoning_efforts: ['low', 'high'] }],
      anthropic: [{ id: 'claude-sonnet', reasoning_efforts: ['low', 'high'] }],
    },
    roles: { designer: [{ provider: 'openai', model: 'gpt-5', effort: 'high' }] },
  }), { headers: { 'Content-Type': 'application/json' } }));
  const retro = mountBoundary(
    <RetroStart
      row={{ key: 'retro:r1', kind: 'retro', id: 'r1', project: 'p1', projectName: 'Project 1', identity: 'p1:r1', label: 'Retro' }}
      close={() => {}}
      navigate={() => {}}
    />,
    retroStore,
  );
  const select = await screen.findByRole('button', { name: /모델/ });
  await waitFor(() => expect(select.hasAttribute('disabled')).toBe(false));
  await user.click(select);
  await user.click(await screen.findByRole('option', { name: 'anthropic / claude-sonnet' }));
  pushPage(retroStore, 'page-2');
  await screen.findByRole('dialog', { name: '새로고침' });
  expect(retro.reloads()).toBe(0);
  retro.unmount();
});

it('keeps WorkspaceScreen inner-Activity TaskCompose drafts protected across Goal switches', async () => {
  const user = userEvent.setup();
  const goalA = { id: 'G-1', seq: 1, title: 'Goal A', status: 'active' };
  const goalB = { id: 'G-2', seq: 2, title: 'Goal B', status: 'active' };
  const taskA = {
    project: 'p1', goal: 'G-1', id: 'T-1', seq: 1, title: 'Task A1', status: 'blocked',
    blocked_reason: 'waiting',
    human_questions: [{ seq: 1, run: 1, summary: 'Need answer', instruction: 'Reply', reason: 'Blocked', at: '2026-01-01T00:00:00Z' }],
    pending_inputs: [],
  };
  const store = makeStore(async input => {
    const url = new URL(String(input), 'http://local');
    if (url.pathname === '/api/design/chats') return Response.json({ chats: [], projects: [{ id: 'p1' }] });
    if (url.pathname.startsWith('/api/log/')) return Response.json([]);
    if (url.pathname === '/api/goal/G-1') return Response.json({ ...goalA, project: 'p1', spec: '', design: '', tasks: [taskA] });
    if (url.pathname === '/api/goal/G-2') return Response.json({ ...goalB, project: 'p1', spec: '', design: '', tasks: [] });
    if (url.pathname === '/api/task/G-1/T-1') return Response.json({ ...taskA, spec: '' });
    return Response.json({});
  });
  const seedWorkspace = (page: string) => act(() => {
    store.base({
      sources: [{
        project: 'p1',
        current: true,
        after: 1,
        snapshot: {
          project: { id: 'p1', name: 'Project 1' },
          engine: { ui_revision: `rev-${page}`, ui_page: page, ui_style: 'style-1' },
          goals: [goalA, goalB],
          tasks: [taskA],
          inbox: [],
          finished: { rev: 'empty', goals: 0 },
        },
      }],
    });
  });
  const drafts = new Map<string, Draft>();
  const storage: ComposeStorage = { async load(key) { return drafts.get(key); }, async save(key, value) { drafts.set(key, value); } };
  let reloads = 0;
  function Host({ path }: { path: string }) {
    const address = readAddress(new URL(path, 'http://local'), { currentProject: 'p1' });
    return (
      <ConsoleDataProvider store={store}>
        <CurrentProjectContext value="p1">
          <ReloadBoundary reload={() => { reloads++; }}>
            <ComposeStorageContext value={storage}>
              <ComposeProvider>
                <ExecutionProvider>
                  <WorkspaceSummaryProvider projects={[{ id: 'p1' }]}>
                    <ReloadActivity mode="visible">
                      <WorkspaceScreen address={address} />
                    </ReloadActivity>
                  </WorkspaceSummaryProvider>
                </ExecutionProvider>
              </ComposeProvider>
            </ComposeStorageContext>
          </ReloadBoundary>
        </CurrentProjectContext>
      </ConsoleDataProvider>
    );
  }
  const view = render(<Host path="/task/G-1/T-1?project=p1" />);
  seedWorkspace('page-1');
  const compose = await screen.findByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(compose, 'goal-a nested draft');

  view.rerender(<Host path="/goal/G-2?project=p1" />);
  await screen.findByRole('heading', { name: /Goal B/ });

  seedWorkspace('page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));

  view.rerender(<Host path="/task/G-1/T-1?project=p1" />);
  expect((await screen.findByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement).value).toBe('goal-a nested draft');
  view.unmount();
});

it('keeps SettingsProvider uncommitted forms and CreateComparison drafts protected while hidden in Activity', async () => {
  const user = userEvent.setup();
  const settingsStore = makeStore(async input => {
    const url = new URL(String(input), 'http://local');
    if (url.pathname.startsWith('/api/settings')) {
      return Response.json({
        revision: 'r1',
        assistant: { name: 'Theora', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules: [] },
        models: {},
      });
    }
    if (url.pathname === '/api/mcp') return Response.json({ servers: [] });
    return Response.json({});
  });
  const settingsAddress = readAddress(new URL('/settings/chat', 'http://local'), { currentProject: 'p1' });
  const assistantSection = { id: 'assistant-profile', tab: 'chat' as const, order: 10, Component: ProfileSettings };
  function SettingsHost() {
    const [hidden, setHidden] = useState(false);
    return <>
      <button type="button" onClick={() => setHidden(value => !value)}>toggle-settings</button>
      <ReloadActivity mode={hidden ? 'hidden' : 'visible'}>
        <SettingsScreen address={settingsAddress} sections={[assistantSection]} />
      </ReloadActivity>
    </>;
  }
  const settingsView = mountBoundary(<SettingsHost />, settingsStore);
  const commandInput = await screen.findByRole('textbox', { name: '명령' }) as HTMLInputElement;
  await user.type(commandInput, 'git status');
  await user.click(screen.getByRole('button', { name: 'toggle-settings' }));

  pushPage(settingsStore, 'page-2');
  const confirmSettings = await screen.findByRole('dialog', { name: '새로고침' });
  expect(settingsView.reloads()).toBe(0);
  await user.click(within(confirmSettings).getByRole('button', { name: '취소' }));
  await user.click(screen.getByRole('button', { name: 'toggle-settings' }));
  expect((screen.getByRole('textbox', { name: '명령' }) as HTMLInputElement).value).toBe('git status');
  settingsView.unmount();

  const compareStore = makeStore(async input => {
    const url = new URL(String(input), 'http://local');
    if (url.pathname === '/api/settings') return Response.json({ models: {} });
    if (url.pathname === '/api/compare/candidates') return Response.json({ rows: [], page: 1, total: 0, without_tools: [] });
    return Response.json({});
  });
  function CompareHost() {
    const [hidden, setHidden] = useState(false);
    return <>
      <button type="button" onClick={() => setHidden(value => !value)}>toggle-compare</button>
      <ReloadActivity mode={hidden ? 'hidden' : 'visible'}>
        <CreateComparison project="p1" titles={[]} />
      </ReloadActivity>
    </>;
  }
  const compareView = mountBoundary(<CompareHost />, compareStore);
  await user.click(screen.getByRole('button', { name: '비교 만들기' }));
  const titleInput = await screen.findByRole('textbox', { name: '제목' }) as HTMLInputElement;
  await user.clear(titleInput);
  await user.type(titleInput, 'unsaved-cmp');
  await user.click(screen.getByRole('button', { name: 'toggle-compare' }));

  pushPage(compareStore, 'page-2');
  const confirmCompare = await screen.findByRole('dialog', { name: '새로고침' });
  expect(compareView.reloads()).toBe(0);
  await user.click(within(confirmCompare).getByRole('button', { name: '취소' }));
  compareView.unmount();
});

it('protects ThemeEditor drafts across tab/screen Activity hides and incomplete ColorControls hex input', async () => {
  const user = userEvent.setup();
  const data = new Map<string, string>();
  const storage: ThemeStorage = {
    getItem: key => data.get(key) ?? null,
    setItem: (key, value) => { data.set(key, value); },
  };
  const settingsStore = makeStore(async input => {
    const url = new URL(String(input), 'http://local');
    if (url.pathname.startsWith('/api/settings')) return Response.json({ revision: 'r1', models: {} });
    return Response.json({});
  });
  function ThemeSettingsHost({ tab, hidden }: { tab: 'theme' | 'execution'; hidden: boolean }) {
    const address = readAddress(new URL(`/settings/${tab}`, 'http://local'), { currentProject: 'p1' });
    return <ThemeServices storage={storage}>
      <ReloadActivity mode={hidden ? 'hidden' : 'visible'}>
        <SettingsScreen address={address} sections={[themeSection]} />
      </ReloadActivity>
    </ThemeServices>;
  }
  let reloads = 0;
  const view = render(
    <ConsoleDataProvider store={settingsStore}>
      <ReloadBoundary reload={() => { reloads++; }}>
        <ThemeSettingsHost tab="theme" hidden={false} />
      </ReloadBoundary>
    </ConsoleDataProvider>,
  );
  pushPage(settingsStore, 'page-1');
  const nameInput = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.type(nameInput, ' 초안');

  // Switch settings tab (inner SettingsScreen Activity hide).
  view.rerender(
    <ConsoleDataProvider store={settingsStore}>
      <ReloadBoundary reload={() => { reloads++; }}>
        <ThemeSettingsHost tab="execution" hidden={false} />
      </ReloadBoundary>
    </ConsoleDataProvider>,
  );
  pushPage(settingsStore, 'page-2');
  const confirmTab = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirmTab).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  // Also hide the entire SettingsScreen (outer ScreenRegion Activity hide).
  view.rerender(
    <ConsoleDataProvider store={settingsStore}>
      <ReloadBoundary reload={() => { reloads++; }}>
        <ThemeSettingsHost tab="execution" hidden={true} />
      </ReloadBoundary>
    </ConsoleDataProvider>,
  );
  pushPage(settingsStore, 'page-3');
  const confirmScreen = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirmScreen).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  view.rerender(
    <ConsoleDataProvider store={settingsStore}>
      <ReloadBoundary reload={() => { reloads++; }}>
        <ThemeSettingsHost tab="theme" hidden={false} />
      </ReloadBoundary>
    </ConsoleDataProvider>,
  );
  expect((await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('나의 테마 초안');
  view.unmount();
});

it('distinguishes clean ColorControls palette from incomplete hex and uncommitted numeric HSV edits', async () => {
  const user = userEvent.setup();
  const data = new Map<string, string>();
  const storage: ThemeStorage = {
    getItem: key => data.get(key) ?? null,
    setItem: (key, value) => { data.set(key, value); },
  };
  const custom = { id: 'custom-1', name: 'Saved Custom', base: 'light', scheme: 'light' as const, vars: { '--p-primary-bg': '#123456' } };
  const rules = [{ selector: ':root', vars: { '--accent': '#5b5bd6', '--p-primary-bg': '#123456' } }];

  // 1. Merely opening the palette for a saved direct color must reload cleanly without confirmation.
  const cleanView = mountBoundary(
    <ThemeServices storage={storage}>
      <ThemeEditor current={custom} rules={rules} />
    </ThemeServices>,
  );
  await user.click(screen.getByRole('button', { name: '주 버튼' }));
  await user.click(await screen.findByRole('button', { name: '주 버튼 · 배경' }));
  expect((await screen.findByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123456');
  pushPage(cleanView.store, 'page-2');
  await waitFor(() => expect(cleanView.reloads()).toBe(1));
  expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
  cleanView.unmount();

  // 2. Partial hex prompts confirmation and retains value/selection/focus on cancel; reverting to saved hex becomes clean again.
  const hexView = mountBoundary(
    <ThemeServices storage={storage}>
      <ThemeEditor current={custom} rules={rules} />
    </ThemeServices>,
  );
  await user.click(screen.getByRole('button', { name: '주 버튼' }));
  await user.click(await screen.findByRole('button', { name: '주 버튼 · 배경' }));
  const hexInput = await screen.findByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hexInput);
  await user.type(hexInput, '#123');
  hexInput.setSelectionRange(1, 4);

  pushPage(hexView.store, 'page-2');
  const confirmHex = await screen.findByRole('dialog', { name: '새로고침' });
  expect(hexView.reloads()).toBe(0);
  // Hold rAF so FocusScope's fallback cannot mask restoring focus before ModalDialog clears inert.
  const origRaf = window.requestAnimationFrame;
  const origCancelRaf = window.cancelAnimationFrame;
  window.requestAnimationFrame = () => 1;
  window.cancelAnimationFrame = () => {};
  try {
    await user.click(within(confirmHex).getByRole('button', { name: '취소' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());
    expect(hexInput.isConnected).toBe(true);
    expect(hexInput.value).toBe('#123');
    expect([hexInput.selectionStart, hexInput.selectionEnd]).toEqual([1, 4]);
    expect(document.activeElement).toBe(hexInput);
  } finally {
    window.requestAnimationFrame = origRaf;
    window.cancelAnimationFrame = origCancelRaf;
  }

  await user.clear(hexInput);
  await user.type(hexInput, '#123456');
  pushPage(hexView.store, 'page-3');
  await waitFor(() => expect(hexView.reloads()).toBe(1));
  expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
  hexView.unmount();
});

it('protects uncommitted numeric HSV edits before blur and reloads cleanly once reverted', async () => {
  const user = userEvent.setup();
  const data = new Map<string, string>();
  const storage: ThemeStorage = {
    getItem: key => data.get(key) ?? null,
    setItem: (key, value) => { data.set(key, value); },
  };
  const custom = { id: 'custom-1', name: 'Saved Custom', base: 'light', scheme: 'light' as const, vars: { '--p-primary-bg': '#123456' } };
  const rules = [{ selector: ':root', vars: { '--accent': '#5b5bd6', '--p-primary-bg': '#123456' } }];
  const numView = mountBoundary(
    <ThemeServices storage={storage}>
      <ThemeEditor current={custom} rules={rules} />
    </ThemeServices>,
  );
  await user.click(screen.getByRole('button', { name: '주 버튼' }));
  await user.click(await screen.findByRole('button', { name: '주 버튼 · 배경' }));
  const palette = await screen.findByRole('dialog', { name: '색 팔레트' });
  const hueInput = within(palette).getAllByLabelText('{0} 값')[0] as HTMLInputElement;
  const committedHue = hueInput.value;
  await user.clear(hueInput);
  await user.type(hueInput, '99');
  expect(hueInput.value).toBe('99');

  pushPage(numView.store, 'page-2');
  const confirmHue = await screen.findByRole('dialog', { name: '새로고침' });
  expect(numView.reloads()).toBe(0);
  await user.click(within(confirmHue).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());
  expect(hueInput.value).toBe('99');
  expect(data.has('customThemes')).toBe(false);

  // Reverting the HSV channel back to the saved value without committing restores clean reload behavior.
  await user.clear(hueInput);
  await user.type(hueInput, committedHue);
  expect(hueInput.value).toBe(committedHue);
  pushPage(numView.store, 'page-3');
  await waitFor(() => expect(numView.reloads()).toBe(1));
  expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
  expect(data.has('customThemes')).toBe(false);
  numView.unmount();
});
