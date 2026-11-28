import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { HeaderServices } from '../../header/HeaderServices';
import { ShellServices } from '../../shell/ShellServices';
import { DetailFacts } from './DetailFacts';
import {
  applyDetailLanguage, createDetailDataFixture, createSlotProbe, makeTaskDetail, mountTaskDetail, setMediaMatch,
} from './detail-test-fixture';
import { resolveDetailTabs } from './tabs';
import type { DetailTabSlotProps } from './tabs';

const originalLanguage = { langCode, languages, t };
let restoreMedia: (() => void) | undefined;

beforeEach(() => {
  applyDetailLanguage('ko');
  restoreMedia = setMediaMatch(() => false);
});
afterEach(() => {
  restoreMedia?.();
  restoreMedia = undefined;
  applyLanguage(originalLanguage);
});

it('copies only the currently selected tab panel across log, overview, decision and goal, and surfaces copy errors', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const decisionCalls: DetailTabSlotProps[] = [];
  const data = createDetailDataFixture();
  const { user, copied } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
    tabSlots: {
      log: createSlotProbe('log', 'LOG_PANEL_SENTINEL', logCalls),
      decision: createSlotProbe('decision', 'DECISION_PANEL_SENTINEL', decisionCalls),
    },
  });

  await screen.findByText('A G-1/T-1 title');
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied[0]).toContain('LOG_PANEL_SENTINEL');
  expect(copied[0]).not.toContain('WHY_A_G-1_T-1');
  expect(copied[0]).not.toContain('DECISION_PANEL_SENTINEL');
  expect(copied[0]).not.toContain('GOAL_DESIGN_A_G-1');

  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.queryByRole('button', { name: '원본 보기' })).toBeNull();
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied[1]).toContain('WHY_A_G-1_T-1');
  expect(copied[1]).not.toContain('LOG_PANEL_SENTINEL');
  expect(copied[1]).not.toContain('DECISION_PANEL_SENTINEL');

  await user.click(screen.getByRole('tab', { name: '결정' }));
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied[2]).toContain('DECISION_PANEL_SENTINEL');
  expect(copied[2]).not.toContain('LOG_PANEL_SENTINEL');
  expect(copied[2]).not.toContain('WHY_A_G-1_T-1');

  await user.click(screen.getByRole('tab', { name: 'Goal' }));
  await screen.findByText('GOAL_DESIGN_A_G-1');
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied[3]).toContain('GOAL_DESIGN_A_G-1');
  expect(copied[3]).not.toContain('LOG_PANEL_SENTINEL');
  expect(copied[3]).not.toContain('DECISION_PANEL_SENTINEL');
  expect(data.calls.filter(call => call.target === 'goal:A/G-1')).toHaveLength(1);
});

it('reports clipboard write failures without throwing', async () => {
  const data = createDetailDataFixture();
  const { user } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
    copy: async () => { throw new Error('clipboard denied'); },
  });
  await screen.findByText('A G-1/T-1 title');
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(screen.getByRole('alert').textContent).toContain('clipboard denied');
});

it('toggles raw with URL and slot synchronization and keeps it through same-Task tab round-trips', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const decisionCalls: DetailTabSlotProps[] = [];
  const data = createDetailDataFixture();
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
    tabSlots: {
      log: createSlotProbe('log', 'LOG_BODY', logCalls),
      decision: createSlotProbe('decision', 'DECISION_BODY', decisionCalls),
    },
  });

  await screen.findByText('A G-1/T-1 title');
  const rawButton = screen.getByRole('button', { name: '원본 보기' });
  expect(rawButton.getAttribute('aria-pressed')).toBe('false');
  expect(new URLSearchParams(window.location.search).has('raw')).toBe(false);

  await user.click(rawButton);
  expect(rawButton.getAttribute('aria-pressed')).toBe('true');
  expect(new URLSearchParams(window.location.search).get('raw')).toBe('1');
  expect(JSON.parse(screen.getByTestId('slot-log-state').textContent ?? '{}').raw).toBe(true);

  for (const [label, tab] of [['개요', 'task'], ['결정', 'decision'], ['Goal', 'goal']] as const) {
    await user.click(screen.getByRole('tab', { name: label }));
    expect(screen.queryByRole('button', { name: '원본 보기' })).toBeNull();
    expect(new URLSearchParams(location.search).get('tab')).toBe(tab);
    expect(new URLSearchParams(location.search).get('raw')).toBe('1');
    expect(logCalls.at(-1)?.raw).toBe(true);
    expect(decisionCalls.at(-1)?.raw).toBe(true);
  }
  await user.click(screen.getByRole('tab', { name: '로그' }));
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('true');
  await user.click(screen.getByRole('button', { name: '원본 보기' }));
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('false');
  expect(new URLSearchParams(window.location.search).has('raw')).toBe(false);
  expect(JSON.parse(screen.getByTestId('slot-log-state').textContent ?? '{}').raw).toBe(false);

  // Slot callback also toggles raw and updates URL.
  await user.click(screen.getByRole('button', { name: 'log-toggle-raw' }));
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('true');
  expect(new URLSearchParams(window.location.search).get('raw')).toBe('1');

  // A run entry suppresses raw=1; leaving that entry must not resurrect the suppressed value.
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&run=12&raw=1');
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('false');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(new URLSearchParams(location.search).has('run')).toBe(false);
  expect(new URLSearchParams(location.search).has('raw')).toBe(false);
  await user.click(screen.getByRole('tab', { name: '로그' }));
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('false');
});

it.each([
  ['run beats decision/tab/raw', '/task/G-1/T-1?source=A&run=12&decision=5&tab=goal&raw=1', '로그', false],
  ['decision beats tab', '/task/G-1/T-1?source=A&decision=5&tab=goal', '결정', null],
  ['tab overrides default', '/task/G-1/T-1?source=A&tab=task', '개요', null],
  ['invalid query falls back to log', '/task/G-1/T-1?source=A&run=0&decision=abc&tab=unknown', '로그', false],
] as const)('applies entry priority: %s', async (_label, path, expectedTab, expectedRaw) => {
  const data = createDetailDataFixture();
  const { user } = mountTaskDetail(data, { path });
  await screen.findByText('A G-1/T-1 title');
  expect(screen.getByRole('tab', { name: expectedTab }).getAttribute('aria-selected')).toBe('true');
  if (expectedRaw !== null) {
    const rawButton = screen.getByRole('button', { name: '원본 보기' });
    expect(rawButton.getAttribute('aria-pressed')).toBe(String(expectedRaw));
    if (path.includes('run=12')) {
      await user.click(rawButton);
      expect(rawButton.getAttribute('aria-pressed')).toBe('true');
      expect(new URLSearchParams(window.location.search).get('raw')).toBe('1');
      expect(new URLSearchParams(window.location.search).has('run')).toBe(false);
      expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');
    }
  }
});

it('re-applies run and decision entry priority after visiting another address or target, while keeping in-visit selection across SSE', async () => {
  const data = createDetailDataFixture();
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&run=12',
  });
  await screen.findByText('A G-1/T-1 title');
  expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');

  // Changing tabs during the same run=12 visit persists across SSE updates.
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  act(() => {
    data.store.rows({ source: 'A', tasks: [{ ...data.tasks['A/G-1/T-1'], round: 5 }] });
  });
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');

  // Leaving through run=13 and returning to run=12 re-applies run priority (log, raw=false).
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&run=13');
  expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&run=12');
  expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');
  expect(screen.getByRole('button', { name: '원본 보기' }).getAttribute('aria-pressed')).toBe('false');

  // Visiting decision=5, switching tab, visiting another target, and returning to decision=5 re-opens decision.
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&decision=5');
  expect(screen.getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  await navigate('/task/G-1/T-2?project=A&source=B&from=tasks');
  await screen.findByText('B G-1/T-2 title');
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&decision=5');
  expect(screen.getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');

  // Plain revisit without run/decision/tab still restores the remembered per-target tab (개요).
  await navigate('/task/G-1/T-2?project=A&source=B&from=tasks');
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks');
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
});

it('writes click and keyboard tab choices to the address and clears the entry override when leaving its tab', async () => {
  const data = createDetailDataFixture();
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status&q=needle&tab=log',
  });
  await screen.findByText('A G-1/T-1 title');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(new URLSearchParams(location.search).get('tab')).toBe('task');
  screen.getByRole('tab', { name: '개요' }).focus();
  await user.keyboard('{ArrowRight}');
  const chosen = new URLSearchParams(location.search);
  expect(chosen.get('tab')).toBe('decision');
  expect(chosen.get('source')).toBe('A');
  expect(chosen.get('from')).toBe('tasks');
  expect(chosen.get('q')).toBe('needle');
  for (const entry of ['run=12', 'decision=5']) {
    await navigate(`/task/G-1/T-1?source=A&${entry}`);
    expect(screen.getByRole('tab', { name: entry.startsWith('run') ? '로그' : '결정' }).getAttribute('aria-selected')).toBe('true');
    await user.click(screen.getByRole('tab', { name: '개요' }));
    const url = location.href;
    expect(new URL(url).searchParams.has(entry.split('=')[0])).toBe(false);
    expect(new URL(url).searchParams.get('tab')).toBe('task');
    await navigate('/task/G-1/T-2?source=A');
    await screen.findByText('A G-1/T-2 title');
    await navigate(url);
    await screen.findByText('A G-1/T-1 title');
    expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  }
});

it('supports Arrow and Home/End tab keyboard navigation and remembers tabs per (project, goal, task)', async () => {
  const data = createDetailDataFixture();
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
  });
  await screen.findByText('A G-1/T-1 title');

  const logTab = screen.getByRole('tab', { name: '로그' });
  logTab.focus();
  await user.keyboard('{ArrowRight}');
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{End}');
  expect(screen.getByRole('tab', { name: 'Goal' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{ArrowLeft}');
  expect(screen.getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Home}');
  expect(logTab.getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{ArrowRight}');
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');

  // Same goal/task id in project B has independent tab memory.
  await navigate('/task/G-1/T-1?project=A&source=B&from=tasks&view=status');
  await screen.findByText('B G-1/T-1 title');
  expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');
  await user.click(screen.getByRole('tab', { name: 'Goal' }));
  await screen.findByText('GOAL_DESIGN_B_G-1');

  // Returning to A/G-1/T-1 restores its own remembered overview tab; B/G-1/T-1 keeps Goal.
  await navigate('/task/G-1/T-1?project=A&source=A&from=tasks&view=status');
  await screen.findByText('A G-1/T-1 title');
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  await navigate('/task/G-1/T-1?project=A&source=B&from=tasks&view=status');
  expect(screen.getByRole('tab', { name: 'Goal' }).getAttribute('aria-selected')).toBe('true');
});

it('separates source from list project, strips run/decision/tab/raw when opening another Task, and preserves list query on return', async () => {
  const data = createDetailDataFixture();
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=B&from=done&view=tasks&q=needle&page=2&run=12&decision=5&tab=goal&raw=1',
  });

  await screen.findByText('B G-1/T-1 title');
  expect(data.calls.find(call => call.target.startsWith('task:'))?.target).toBe('task:B/G-1/T-1');
  expect(screen.getByText(/Beta/).textContent).toContain('BE-1');

  // Switch to Goal tab and open B/G-1/T-2 through GoalTab's onOpenTask.
  await user.click(screen.getByRole('tab', { name: 'Goal' }));
  await screen.findByText('GOAL_DESIGN_B_G-1');
  await user.click(screen.getByRole('button', { name: /T-2 \| B G-1\/T-2 title/ }));

  await screen.findByText('B G-1/T-2 title');
  expect(window.location.pathname).toBe('/task/G-1/T-2');
  const nextQuery = new URLSearchParams(window.location.search);
  expect(nextQuery.get('project')).toBe('A');
  expect(nextQuery.get('source')).toBe('B');
  expect(nextQuery.get('from')).toBe('done');
  expect(nextQuery.get('view')).toBe('tasks');
  expect(nextQuery.get('q')).toBe('needle');
  expect(nextQuery.get('page')).toBe('2');
  for (const stripped of ['run', 'decision', 'tab', 'raw']) expect(nextQuery.has(stripped)).toBe(false);
  expect(screen.getByText(/Commit 1234567890ab/)).toBeTruthy();

  // Dismissing returns to /done with list query intact and detail params removed.
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(window.location.pathname).toBe('/done');
  const returnQuery = new URLSearchParams(window.location.search);
  expect(returnQuery.get('project')).toBe('A');
  expect(returnQuery.get('view')).toBe('tasks');
  expect(returnQuery.get('q')).toBe('needle');
  expect(returnQuery.get('page')).toBe('2');
  for (const stripped of ['source', 'from', 'run', 'decision', 'tab', 'raw']) expect(returnQuery.has(stripped)).toBe(false);

  // Omitted source falls back to starting project A while preserving empty list project filter.
  await navigate('/task/G-1/T-1?project=&from=tasks&view=goals&q=alpha');
  await screen.findByText('A G-1/T-1 title');
  expect(data.calls.filter(call => call.target.startsWith('task:')).at(-1)?.target).toBe('task:A/G-1/T-1');
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(window.location.pathname).toBe('/tasks');
  expect(new URLSearchParams(window.location.search).get('view')).toBe('goals');
  expect(new URLSearchParams(window.location.search).get('q')).toBe('alpha');
  expect(new URLSearchParams(window.location.search).get('project')).toBe('');
});

it('delivers distinct selected, hostActive and documentVisible states plus navigation callbacks to injected slot consumers', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const decisionCalls: DetailTabSlotProps[] = [];
  let releaseTask!: (body: unknown, status?: number) => void;
  const data = createDetailDataFixture({
    responses: {
      'task:A/G-1/T-1': { kind: 'deferred', onRequest: resolve => { releaseTask = resolve; } },
    },
  });
  const { user, setHostActive, setDocumentVisible } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
    tabSlots: {
      log: createSlotProbe('log', 'SLOT_LOG', logCalls),
      decision: createSlotProbe('decision', 'SLOT_DECISION', decisionCalls),
    },
  });

  const readState = (name: string) => JSON.parse(screen.getByTestId(`slot-${name}-state`).textContent ?? '{}');
  expect(readState('log')).toMatchObject({
    taskRef: { project: 'A', goal: 'G-1', task: 'T-1' }, loadedTitle: null,
    selected: true, hostActive: true, documentVisible: true, raw: false,
  });
  expect(readState('decision')).toMatchObject({ selected: false, hostActive: true, documentVisible: true });

  await act(async () => releaseTask(data.tasks['A/G-1/T-1']));
  expect(readState('log').loadedTitle).toBe('A G-1/T-1 title');

  await user.click(screen.getByRole('tab', { name: '결정' }));
  expect(readState('log')).toMatchObject({ selected: false, hostActive: true, documentVisible: true });
  expect(readState('decision')).toMatchObject({ selected: true, hostActive: true, documentVisible: true });

  await setHostActive(false);
  expect(readState('decision')).toMatchObject({ selected: true, hostActive: false, documentVisible: true });
  await setDocumentVisible(false);
  expect(readState('decision')).toMatchObject({ selected: true, hostActive: false, documentVisible: false });
  await setHostActive(true);
  await setDocumentVisible(true);
  expect(readState('decision')).toMatchObject({ selected: true, hostActive: true, documentVisible: true });

  // Slot onOpenTask navigates to B/G-1/T-2 and loads its distinct target data.
  await user.click(screen.getByRole('button', { name: 'decision-open-b-u' }));
  await screen.findByText('B G-1/T-2 title');
  expect(readState('log').taskRef).toEqual({ project: 'B', goal: 'G-1', task: 'T-2' });

  // Slot onNavigate reaches the requested destination.
  await user.click(screen.getByRole('button', { name: 'log-go-list' }));
  expect(window.location.pathname).toBe('/tasks');
  expect(new URLSearchParams(window.location.search).get('view')).toBe('goals');
});

it('collapses compose by default without questions, auto-opens on questions, and preserves mounted draft across collapse/reopen and SSE', async () => {
  const question = { seq: 11, run: 1, summary: 'Need confirmation', instruction: 'Pick option', reason: 'Scope', at: '' };
  const data = createDetailDataFixture({
    tasks: {
      'A/G-1/T-2': makeTaskDetail('A', 'G-1', 'T-2', { human_questions: [question] }),
    },
  });
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
  });
  await screen.findByText('A G-1/T-1 title');

  // Without questions or saved preference, compose starts collapsed.
  const toggle = screen.getByRole('button', { name: '답변 · 지시' });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByRole('textbox', { name: '답변 · 지시' })).toBeNull();

  // Expanding reveals TaskCompose; typing, collapsing, and re-expanding preserves draft and mounted editor.
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  const editor = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(editor, { target: { value: 'keep across collapse' } });
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByRole('textbox', { name: '답변 · 지시' })).toBeNull();
  await user.click(toggle);
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(editor);
  expect(editor.value).toBe('keep across collapse');

  // Collapsing again, then navigating to a Task with a human question auto-opens compose.
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  await navigate('/task/G-1/T-2?project=A&source=A&from=tasks&view=status');
  await screen.findByText('Need confirmation');
  const questionToggle = screen.getByRole('button', { name: '답변 · 지시' });
  expect(questionToggle.getAttribute('aria-expanded')).toBe('true');

  // Typing in the auto-opened composer and receiving an SSE clearing human_questions keeps compose open, focused and intact.
  const questionEditor = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(questionEditor, { target: { value: 'answering live' } });
  questionEditor.focus();
  questionEditor.setSelectionRange(3, 9);
  act(() => {
    data.store.rows({
      source: 'A',
      tasks: [{ ...data.tasks['A/G-1/T-2'], human_questions: [], status: 'running' }],
    });
  });
  expect(questionToggle.getAttribute('aria-expanded')).toBe('true');
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(questionEditor);
  expect(questionEditor.value).toBe('answering live');
  expect(questionEditor.selectionStart).toBe(3);
  expect(questionEditor.selectionEnd).toBe(9);
  expect(document.activeElement).toBe(questionEditor);

  // User can still explicitly collapse it afterwards.
  await user.click(questionToggle);
  expect(questionToggle.getAttribute('aria-expanded')).toBe('false');

  // Ended Task without a draft hides the compose disclosure.
  await navigate('/task/G-1/T-2?project=A&source=B&from=tasks&view=status');
  await screen.findByText('B G-1/T-2 title');
  expect(screen.queryByRole('button', { name: '답변 · 지시' })).toBeNull();
});

it.each([
  ['done', { status: 'done' }],
  ['closed', { status: 'blocked', closed: true, blocked_reason: 'closed: stop' }],
] as const)('hides compose disclosure after send clears draft and Task becomes %s via SSE, while keeping unsubmitted drafts visible', async (_label, endedFields) => {
  const data = createDetailDataFixture({
    responses: {
      '/task/tell?project=A': { kind: 'ok', body: { message: 'ok' } },
    },
  });
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
  });
  await screen.findByText('A G-1/T-1 title');

  // Type and send a tell instruction so TaskCompose clears the draft programmatically.
  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const editor = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(editor, { target: { value: 'ship this' } });
  await user.click(screen.getByRole('button', { name: '지시' }));
  await waitFor(() => expect(editor.value).toBe(''));

  // Once the Task ends via SSE with an empty draft, the outer disclosure disappears completely.
  act(() => {
    data.store.rows({ source: 'A', tasks: [{ ...data.tasks['A/G-1/T-1'], ...endedFields }] });
  });
  await waitFor(() => expect(screen.queryByRole('button', { name: '답변 · 지시' })).toBeNull());

  // Contrast: on another Task where the user keeps an unsubmitted draft, ending via SSE keeps it readable.
  await navigate('/task/G-1/T-2?project=A&source=A&from=tasks&view=status');
  await screen.findByText('A G-1/T-2 title');
  const secondEditor = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(secondEditor, { target: { value: 'unsent note' } });
  act(() => {
    data.store.rows({ source: 'A', tasks: [{ ...data.tasks['A/G-1/T-2'], ...endedFields }] });
  });
  expect(screen.getByRole('button', { name: '답변 · 지시' })).toBeTruthy();
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' }).value).toBe('unsent note');
});

it('handles target-scoped failure retry, 404, delayed out-of-order responses, SSE draft preservation and post-import language', async () => {
  let releaseSlowA!: (body: unknown, status?: number) => void;
  const data = createDetailDataFixture({
    responses: {
      'task:A/G-1/T-1': [
        { kind: 'error', status: 500, body: { error: 'backend unavailable' } },
        { kind: 'ok', body: makeTaskDetail('A', 'G-1', 'T-1', { title: 'Recovered A' }) },
        { kind: 'deferred', onRequest: resolve => { releaseSlowA = resolve; } },
      ],
      'task:B/G-1/T-99': { kind: 'error', status: 404, body: { error: 'no such task' } },
    },
  });
  const { user, navigate } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
  });

  await screen.findByRole('alert');
  expect(screen.getByRole('alert').textContent).toContain('backend unavailable');
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findByText('Recovered A');

  // Open compose and verify SSE update preserves draft/selection/focus while updating header status.
  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const editor = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(editor, { target: { value: 'keep my draft' } });
  editor.focus();
  editor.setSelectionRange(2, 6);
  act(() => {
    data.store.rows({
      source: 'A',
      tasks: [{ ...data.tasks['A/G-1/T-1'], title: 'Recovered A', status: 'running', execution: { active: true, selected: true, generation: 2 } }],
    });
  });
  expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(editor);
  expect(editor.value).toBe('keep my draft');
  expect(editor.selectionStart).toBe(2);
  expect(editor.selectionEnd).toBe(6);
  expect(document.activeElement).toBe(editor);
  expect(within(screen.getByRole('banner')).getByText('실행 중')).toBeTruthy();

  // Delayed A/G-1/T-1 response must not overwrite B/G-1/T-2 after navigating away.
  act(() => { data.store.tables({ project: 'A', tables: ['tasks'] }); });
  await waitFor(() => expect(releaseSlowA).toBeTypeOf('function'));
  await navigate('/task/G-1/T-2?project=A&source=B&from=tasks&view=status');
  await screen.findByText('B G-1/T-2 title');
  await act(async () => releaseSlowA(makeTaskDetail('A', 'G-1', 'T-1', { title: 'Stale A' })));
  expect(screen.queryByText('Stale A')).toBeNull();
  expect(screen.getByText('B G-1/T-2 title')).toBeTruthy();

  // Target-scoped 404 keeps header dismiss available.
  await navigate('/task/G-1/T-99?project=A&source=B&from=decisions&q=d1&page=3');
  await screen.findByText('대상을 찾을 수 없습니다.');
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(window.location.pathname).toBe('/decisions');
  expect(new URLSearchParams(window.location.search).get('q')).toBe('d1');
  expect(new URLSearchParams(window.location.search).get('page')).toBe('3');
});

it('renders mobile two-row header controls with expandable title, single status tag, and loaded English language', async () => {
  restoreMedia?.();
  restoreMedia = setMediaMatch(query => query === '(width < 689px)');
  applyDetailLanguage('en');
  const data = createDetailDataFixture();
  const { user } = mountTaskDetail(data, {
    path: '/task/G-1/T-1?project=A&source=A&from=tasks&view=status',
  });

  await screen.findByText('A G-1/T-1 title');
  const header = screen.getByRole('banner');
  expect(within(header).getByRole('button', { name: 'Back' })).toBeTruthy();
  expect(within(header).queryByRole('button', { name: 'Close' })).toBeNull();
  expect(screen.getByRole('tab', { name: 'Log' })).toBeTruthy();
  expect(screen.getByRole('tab', { name: 'Overview' })).toBeTruthy();
  expect(screen.getByRole('tab', { name: 'Decisions' })).toBeTruthy();
  expect(screen.getByRole('button', { name: 'View original' })).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Answer · Instruction' })).toBeTruthy();

  const titleButton = within(header).getByRole('button', { name: 'A G-1/T-1 title' });
  expect(titleButton.getAttribute('aria-expanded')).toBe('false');
  await user.click(titleButton);
  expect(titleButton.getAttribute('aria-expanded')).toBe('true');
  titleButton.focus();
  await user.keyboard('{Enter}');
  expect(titleButton.getAttribute('aria-expanded')).toBe('false');
  await user.keyboard(' ');
  expect(titleButton.getAttribute('aria-expanded')).toBe('true');

  // Header shows status once alongside process text, without extra decorative badges.
  expect(within(header).getAllByText('대기')).toHaveLength(1);
  expect(within(header).getByText('Attempt 1 · Review round 2')).toBeTruthy();
});

it('rejects duplicate tab registrations in resolveDetailTabs', () => {
  const Stub = () => null;
  expect(() => resolveDetailTabs([
    { id: 'log', Component: Stub },
    { id: 'log', Component: Stub },
  ])).toThrow(/already registered: log/);
});

it('uses /api/projects prefix in DetailFacts context line when SSE snapshot omits prefix', async () => {
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'WM' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A', name: 'Alpha', prefix: 'WM' }] });
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { project: { id: 'A', name: 'Alpha' }, tasks: [], goals: [] } }] });
  store.setVisible(true);
  const task = makeTaskDetail('A', 'G-1', 'T-1', { goal_seq: 4, goal_title: 'Prefix Goal' });
  render(<ConsoleDataProvider store={store}><HeaderServices><ShellServices>
    <DetailFacts taskRef={{ project: 'A', goal: 'G-1', task: 'T-1' }} task={task} now={Date.now()} mobile={false} onDismiss={() => {}} />
  </ShellServices></HeaderServices></ConsoleDataProvider>);
  expect(await screen.findByText('WM-4')).toBeTruthy();
});
