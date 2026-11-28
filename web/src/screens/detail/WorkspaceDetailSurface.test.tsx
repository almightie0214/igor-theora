import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import {
  applyDetailLanguage, createDetailDataFixture, createSlotProbe, makeTaskDetail, mountWorkspaceDetailSurface,
} from './detail-test-fixture';
import type { DetailTabSlotProps } from './tabs';
import { workspaceDetailLifecycle } from './WorkspaceDetail';

const originalLanguage = { langCode, languages, t };
const originalWidth = window.innerWidth;

function readProgressLifecycle() {
  return JSON.parse(screen.getByTestId('progress-lifecycle').textContent ?? '{}');
}

function readSlotState(name: string) {
  return JSON.parse(screen.getByTestId(`slot-${name}-state`).textContent ?? '{}');
}

function detailEntry() {
  const frame = screen.getByRole('region', { name: 'Task 상세' });
  return frame.closest<HTMLElement>('[data-detail-entry]')!;
}

function detailBody() {
  return screen.getByRole('region', { name: 'Task 상세' }).querySelector<HTMLElement>('.detail-body')!;
}

function captureFocusIn() {
  const targets: Element[] = [];
  const listener = (event: FocusEvent) => {
    if (event.target instanceof Element) targets.push(event.target);
  };
  document.addEventListener('focusin', listener, true);
  return {
    targets,
    clear: () => { targets.length = 0; },
    stop: () => { document.removeEventListener('focusin', listener, true); },
  };
}

beforeEach(() => {
  applyDetailLanguage('ko');
});

afterEach(() => {
  window.innerWidth = originalWidth;
  applyLanguage(originalLanguage);
});

it.each([
  [false, true, true, { detailDisplayed: false, progressVisible: true, detailDemand: false, progressDemand: true }],
  [false, true, false, { detailDisplayed: false, progressVisible: true, detailDemand: false, progressDemand: false }],
  [false, false, true, { detailDisplayed: false, progressVisible: false, detailDemand: false, progressDemand: false }],
  [true, true, true, { detailDisplayed: true, progressVisible: false, detailDemand: true, progressDemand: false }],
  [true, true, false, { detailDisplayed: true, progressVisible: false, detailDemand: false, progressDemand: false }],
  [true, false, true, { detailDisplayed: false, progressVisible: false, detailDemand: false, progressDemand: false }],
  [true, false, false, { detailDisplayed: false, progressVisible: false, detailDemand: false, progressDemand: false }],
] as const)('separates logical open (%s), surface display (%s), and document visibility (%s)', (open, surface, doc, want) => {
  expect(workspaceDetailLifecycle(open, surface, doc)).toEqual({
    detailOpen: open,
    surfaceVisible: surface,
    ...want,
  });
});

it('handles address open/close, target switch, history back/forward, retained DOMs, scroll, demand, and opener/fallback focus', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const data = createDetailDataFixture();
  const mounted = mountWorkspaceDetailSurface(data, {
    path: '/goal/G-1?project=A',
    width: 1200,
    tabSlots: { log: createSlotProbe('log', 'LOG_BODY', logCalls) },
  });
  const { user, navigate, setExpanded, setHidePrimaryLink } = mounted;

  expect(readProgressLifecycle()).toMatchObject({ detailOpen: false, progressDemand: true, detailDemand: false });
  expect(data.calls.filter(call => call.target.startsWith('task:'))).toHaveLength(0);

  // Prepare progress expansion, draft, selection, and scroll before opening detail.
  await user.click(screen.getByRole('button', { name: 'A G-1/T-1 펼침' }));
  const progressDraft = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '진행 초안' });
  fireEvent.change(progressDraft, { target: { value: 'keep progress draft' } });
  progressDraft.setSelectionRange(2, 8, 'backward');
  const progressHost = progressDraft.closest<HTMLElement>('.workspace-detail-progress')!;
  progressHost.scrollTop = 140;

  // Open A/G-1/T-1 via the T-1 opener link.
  const opener = screen.getByRole('link', { name: 'T-1' });
  await user.click(opener);
  await screen.findByText('A G-1/T-1 title');
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: true, detailDisplayed: true, progressDemand: false, detailDemand: true });
  expect(readSlotState('log')).toMatchObject({ hostActive: true, documentVisible: true, selected: true });
  expect(screen.queryByRole('textbox', { name: '진행 초안' })).toBeNull();
  expect(detailEntry().contains(document.activeElement)).toBe(true);

  // Edit A/G-1/T-1 detail draft, select overview tab, and scroll detail body.
  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const detailDraftT = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(detailDraftT, { target: { value: 'draft for t' } });
  detailDraftT.setSelectionRange(1, 6, 'backward');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  const bodyT = detailBody();
  bodyT.scrollTop = 85;

  // Switch to A/G-1/T-2 while retaining A/G-1/T-1 DOM.
  await navigate('/task/G-1/T-2?project=A&source=A');
  await screen.findByText('A G-1/T-2 title');
  expect(detailEntry().contains(document.activeElement)).toBe(true);

  // Real browser history Back returns to A/G-1/T-1 with exact DOM node, draft, selection, tab, and scroll.
  await act(async () => { window.history.back(); });
  await screen.findByText('A G-1/T-1 title');
  expect(window.location.pathname).toBe('/task/G-1/T-1');
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(detailDraftT);
  expect(detailDraftT.value).toBe('draft for t');
  expect([detailDraftT.selectionStart, detailDraftT.selectionEnd, detailDraftT.selectionDirection]).toEqual([1, 6, 'backward']);
  expect(bodyT.scrollTop).toBe(85);

  // History Back again closes detail and restores opener focus, progress DOM/draft/selection/expansion, scroll, and demand.
  await act(async () => { window.history.back(); });
  expect(window.location.pathname).toBe('/goal/G-1');
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: false, progressDemand: true, detailDemand: false });
  expect(document.activeElement).toBe(opener);
  expect(screen.getByRole('button', { name: 'A G-1/T-1 펼침' }).getAttribute('aria-expanded')).toBe('true');
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '진행 초안' })).toBe(progressDraft);
  expect(progressDraft.value).toBe('keep progress draft');
  expect([progressDraft.selectionStart, progressDraft.selectionEnd, progressDraft.selectionDirection]).toEqual([2, 8, 'backward']);
  expect(progressHost.scrollTop).toBe(140);

  // History Forward re-opens A/G-1/T-1 with the same retained DOM and enters detail focus; Close button returns to opener.
  await act(async () => { window.history.forward(); });
  await screen.findByText('A G-1/T-1 title');
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(detailDraftT);
  expect(detailEntry().contains(document.activeElement)).toBe(true);
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(window.location.pathname).toBe('/goal/G-1');
  expect(document.activeElement).toBe(opener);

  // Open via nested "로그 전체", collapse the row so that opener becomes hidden, and verify same-target fallback to T-1.
  await user.click(screen.getByRole('link', { name: '로그 전체' }));
  await screen.findByText('A G-1/T-1 title');
  await setExpanded(false);
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(document.activeElement).toBe(opener);

  // When no same-target control remains visible, closing returns focus to the visible progress container (not body).
  await user.click(opener);
  await setHidePrimaryLink(true);
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(document.activeElement).toBe(progressHost);
});

it('drops and resumes demand across document visibility round-trips without stealing focus, selection, or scroll', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const data = createDetailDataFixture();
  const { user, setDocumentVisible } = mountWorkspaceDetailSurface(data, {
    path: '/task/G-1/T-1?project=A&source=A',
    width: 1200,
    tabSlots: { log: createSlotProbe('log', 'LOG_BODY', logCalls) },
  });

  await screen.findByText('A G-1/T-1 title');
  const entry = detailEntry();
  let entryFocuses = 0;
  entry.addEventListener('focus', () => { entryFocuses++; });

  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const compose = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(compose, { target: { value: 'live compose text' } });
  compose.focus();
  compose.setSelectionRange(2, 7, 'backward');
  const body = detailBody();
  body.scrollTop = 90;

  const callsBeforeHide = data.calls.filter(call => call.target === 'task:A/G-1/T-1').length;
  await setDocumentVisible(false);
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: true, detailDisplayed: true, detailDemand: false, progressDemand: false });
  expect(readSlotState('log')).toMatchObject({ hostActive: true, documentVisible: false });

  // Table invalidation while document is hidden must not start a network read.
  act(() => { data.store.tables({ project: 'A', tables: ['tasks'] }); });
  expect(data.calls.filter(call => call.target === 'task:A/G-1/T-1')).toHaveLength(callsBeforeHide);

  await setDocumentVisible(true);
  await waitFor(() => expect(data.calls.filter(call => call.target === 'task:A/G-1/T-1')).toHaveLength(callsBeforeHide + 1));
  expect(readSlotState('log')).toMatchObject({ hostActive: true, documentVisible: true });
  expect(document.activeElement).toBe(compose);
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(compose);
  expect([compose.selectionStart, compose.selectionEnd, compose.selectionDirection]).toEqual([2, 7, 'backward']);
  expect(body.scrollTop).toBe(90);
  expect(entryFocuses).toBe(0);

  // Closing detail and repeating document visibility round-trip drops/resumes progressDemand without disturbing progress input.
  await user.click(screen.getByRole('button', { name: '닫기' }));
  await user.click(screen.getByRole('button', { name: 'A G-1/T-1 펼침' }));
  const progressDraft = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '진행 초안' });
  fireEvent.change(progressDraft, { target: { value: 'progress live text' } });
  progressDraft.focus();
  progressDraft.setSelectionRange(1, 6, 'backward');
  const progressHost = progressDraft.closest<HTMLElement>('.workspace-detail-progress')!;
  progressHost.scrollTop = 110;
  await setDocumentVisible(false);
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: false, progressVisible: true, progressDemand: false });
  await setDocumentVisible(true);
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: false, progressVisible: true, progressDemand: true });
  expect(document.activeElement).toBe(progressDraft);
  expect([progressDraft.selectionStart, progressDraft.selectionEnd, progressDraft.selectionDirection]).toEqual([1, 6, 'backward']);
  expect(progressHost.scrollTop).toBe(110);
});

it('preserves tab focus, detail draft/DOM/scroll, and drops hidden detail demand across Progress <-> Chat arrow round-trips', async () => {
  const logCalls: DetailTabSlotProps[] = [];
  const data = createDetailDataFixture();
  const { user } = mountWorkspaceDetailSurface(data, {
    path: '/task/G-1/T-1?project=A&source=A',
    width: 900,
    tabSlots: { log: createSlotProbe('log', 'LOG_BODY', logCalls) },
  });

  await screen.findByText('A G-1/T-1 title');
  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const compose = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(compose, { target: { value: 'retained detail note' } });
  compose.setSelectionRange(1, 5, 'backward');
  const body = detailBody();
  body.scrollTop = 75;

  const progressTab = screen.getByRole('tab', { name: '진행' });
  const chatTab = screen.getByRole('tab', { name: '대화' });
  progressTab.focus();
  await user.keyboard('{ArrowRight}');
  expect(document.activeElement).toBe(chatTab);
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: true, detailDisplayed: false, detailDemand: false, progressDemand: false });
  expect(readSlotState('log')).toMatchObject({ hostActive: false, documentVisible: true });
  expect(screen.queryByRole('button', { name: '닫기' })).toBeNull();
  expect(screen.getByRole('textbox', { name: '대화 작성' })).toBeTruthy();

  const callsOnChat = data.calls.filter(call => call.target === 'task:A/G-1/T-1').length;
  act(() => { data.store.tables({ project: 'A', tables: ['tasks'] }); });
  expect(data.calls.filter(call => call.target === 'task:A/G-1/T-1')).toHaveLength(callsOnChat);

  // Returning with ArrowLeft keeps focus on the 진행 tab without stealing into detail.
  await user.keyboard('{ArrowLeft}');
  expect(document.activeElement).toBe(progressTab);
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: true, detailDisplayed: true, detailDemand: true, progressDemand: false });
  expect(readSlotState('log')).toMatchObject({ hostActive: true, documentVisible: true });
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(compose);
  expect(compose.value).toBe('retained detail note');
  expect([compose.selectionStart, compose.selectionEnd, compose.selectionDirection]).toEqual([1, 5, 'backward']);
  expect(body.scrollTop).toBe(75);
});

it('never steals focus from an external header input on async response, document visibility return, or surface visibility return', async () => {
  let releaseTask!: (body: unknown, status?: number) => void;
  const data = createDetailDataFixture({
    responses: {
      'task:A/G-1/T-1': { kind: 'deferred', onRequest: resolve => { releaseTask = resolve; } },
    },
  });
  const { user, navigate, setDocumentVisible, setPane, setScreenVisible } = mountWorkspaceDetailSurface(data, {
    path: '/task/G-1/T-1?project=A&source=A',
    width: 900,
  });

  const headerInput = screen.getByRole<HTMLInputElement>('textbox', { name: '헤더 검색' });
  await user.click(headerInput);
  fireEvent.change(headerInput, { target: { value: 'query text' } });
  headerInput.setSelectionRange(2, 6, 'backward');

  // 1. Async task detail response resolves while header input holds focus.
  await act(async () => releaseTask(makeTaskDetail('A', 'G-1', 'T-1', { title: 'Loaded A' })));
  expect(screen.getByText('Loaded A')).toBeTruthy();
  expect(document.activeElement).toBe(headerInput);
  expect([headerInput.selectionStart, headerInput.selectionEnd, headerInput.selectionDirection]).toEqual([2, 6, 'backward']);

  // 2. Document visibility round-trip.
  await setDocumentVisible(false);
  await setDocumentVisible(true);
  expect(document.activeElement).toBe(headerInput);

  // 3. Pane visibility round-trip (progress -> chat -> progress).
  await setPane('chat');
  await setPane('progress');
  expect(document.activeElement).toBe(headerInput);

  // 4. Enclosing screen visibility round-trip.
  await setScreenVisible(false);
  await setScreenVisible(true);
  expect(document.activeElement).toBe(headerInput);
  expect([headerInput.selectionStart, headerInput.selectionEnd, headerInput.selectionDirection]).toEqual([2, 6, 'backward']);

  // 5. Closing detail via address change while external header input is focused keeps header input focus.
  await navigate('/goal/G-1?project=A');
  expect(readProgressLifecycle()).toMatchObject({ detailOpen: false, progressDemand: true });
  expect(document.activeElement).toBe(headerInput);
  expect([headerInput.selectionStart, headerInput.selectionEnd, headerInput.selectionDirection]).toEqual([2, 6, 'backward']);
});

it('keeps mobile Back and Progress/Chat tabs operable when another preserved Goal has a hidden open detail', async () => {
  const preservedLogCalls: DetailTabSlotProps[] = [];
  let releasePreservedRefresh!: (body: unknown, status?: number) => void;
  const data = createDetailDataFixture({
    responses: {
      'task:B/G-1/T-1': [
        { kind: 'ok', body: makeTaskDetail('B', 'G-1', 'T-1', { title: 'Preserved B detail' }) },
        { kind: 'deferred', onRequest: resolve => { releasePreservedRefresh = resolve; } },
      ],
    },
  });
  const { user, setActiveGoal, getBackPresses } = mountWorkspaceDetailSurface(data, {
    path: '/goal/G-1?project=A',
    width: 390,
    preservedGoalPath: '/task/G-1/T-1?project=A&source=B',
    preservedTabSlots: { log: createSlotProbe('preserved', 'PRESERVED_LOG', preservedLogCalls) },
  });

  // Hidden preserved Goal has a logically open detail, yet zero demand and does not hide active Goal's mobile nav.
  expect(data.calls.filter(call => call.target === 'task:B/G-1/T-1')).toHaveLength(0);
  expect(readSlotState('preserved')).toMatchObject({ hostActive: false });
  expect(screen.getByRole('tab', { name: '진행' })).toBeTruthy();
  expect(screen.getByRole('tab', { name: '대화' })).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(getBackPresses()).toBe(1);
  await user.click(screen.getByRole('button', { name: 'Goal G-1 열기' }));

  // Switch to the preserved Goal: its detail becomes displayed, loads, and hides workspace mobile nav.
  await setActiveGoal('preserved');
  await screen.findByText('Preserved B detail');
  expect(readSlotState('preserved')).toMatchObject({ hostActive: true });
  expect(screen.queryByRole('tab', { name: '대화' })).toBeNull();
  const detailHeader = within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '뒤로' });
  expect(detailHeader).toBeTruthy();

  // Trigger a refresh on B/G-1/T-1, switch back to primary Goal, focus its progress draft, and resolve late response.
  act(() => { data.store.tables({ project: 'B', tables: ['tasks'] }); });
  await waitFor(() => expect(releasePreservedRefresh).toBeTypeOf('function'));
  await setActiveGoal('primary');
  await user.click(screen.getByRole('button', { name: 'A G-1/T-1 펼침' }));
  const draft = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '진행 초안' });
  draft.focus();
  await act(async () => releasePreservedRefresh(makeTaskDetail('B', 'G-1', 'T-1', { title: 'Late B' })));
  expect(document.activeElement).toBe(draft);
  expect(screen.getByRole('tab', { name: '대화' })).toBeTruthy();
  expect(screen.getByRole('button', { name: '뒤로' })).toBeTruthy();
});

it('keeps mobile Back and tabs operable across 900 -> 390 resize when Chat is selected with detail behind Progress', async () => {
  const data = createDetailDataFixture();
  const { user, resize, getBackPresses } = mountWorkspaceDetailSurface(data, {
    path: '/goal/G-1?project=A',
    width: 900,
  });

  // Open detail on 진행 from T-1 at 900px (!wide), verify detail entry receives focus, then switch to 대화 and edit chat composer.
  const opener = screen.getByRole('link', { name: 'T-1' });
  await user.click(opener);
  await screen.findByText('A G-1/T-1 title');
  expect(document.activeElement).toBe(detailEntry());
  await user.click(screen.getByRole('tab', { name: '대화' }));
  const chatInput = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '대화 작성' });
  await user.click(chatInput);
  fireEvent.change(chatInput, { target: { value: 'chat stays intact' } });
  chatInput.setSelectionRange(3, 9, 'backward');
  chatInput.scrollTop = 50;

  // Shrink 900 -> 390 while 대화 is selected: chat state stays intact and mobile Back + tabs remain visible & operable.
  await resize(390);
  expect(screen.getByRole<HTMLTextAreaElement>('textbox', { name: '대화 작성' })).toBe(chatInput);
  expect(document.activeElement).toBe(chatInput);
  expect(chatInput.value).toBe('chat stays intact');
  expect([chatInput.selectionStart, chatInput.selectionEnd, chatInput.selectionDirection]).toEqual([3, 9, 'backward']);
  expect(chatInput.scrollTop).toBe(50);
  expect(screen.getByRole('tab', { name: '진행' })).toBeTruthy();
  expect(screen.getByRole('tab', { name: '대화' })).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(getBackPresses()).toBe(1);
  await user.click(screen.getByRole('button', { name: 'Goal G-1 열기' }));

  // Selecting 진행 at 390 displays the detail, hides workspace Back/tabs, rescues focus into detail, and keeps detail Back operable.
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(screen.queryByRole('tab', { name: '대화' })).toBeNull();
  expect(document.activeElement).toBe(detailEntry());
  const detailBack = within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '뒤로' });
  await user.click(detailBack);

  // Closing detail restores Goal progress, opener focus, and workspace mobile Back + tabs.
  expect(document.activeElement).toBe(opener);
  expect(screen.getByRole('tab', { name: '진행' })).toBeTruthy();
  expect(screen.getByRole('tab', { name: '대화' })).toBeTruthy();
  expect(screen.getByRole('button', { name: '뒤로' })).toBeTruthy();
});

it.each([900, 390])('moves focus once without intermediate pane overwrite on %ipx open and close', async width => {
  const data = createDetailDataFixture();
  const { user } = mountWorkspaceDetailSurface(data, { path: '/goal/G-1?project=A', width });
  const opener = screen.getByRole('link', { name: 'T-1' });
  const log = captureFocusIn();
  try {
    opener.focus();
    log.clear();
    await user.click(opener);
    await screen.findByText('A G-1/T-1 title');
    const entry = detailEntry();
    expect(document.activeElement).toBe(entry);
    expect(log.targets).toEqual([entry]);

    const dismiss = within(screen.getByRole('region', { name: 'Task 상세' }))
      .getByRole('button', { name: width < 689 ? '뒤로' : '닫기' });
    dismiss.focus();
    log.clear();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(opener);
    expect(log.targets).toEqual([opener]);
  } finally {
    log.stop();
  }
});

it('focuses the detail entry once on initial 390px detail mount without WorkspaceLayout area overwrite', async () => {
  const data = createDetailDataFixture();
  const log = captureFocusIn();
  try {
    mountWorkspaceDetailSurface(data, { path: '/task/G-1/T-1?project=A&source=A', width: 390, listVisible: false });
    const entry = detailEntry();
    expect(document.activeElement).toBe(entry);
    expect(log.targets).toEqual([entry]);
    await screen.findByText('A G-1/T-1 title');
    expect(document.activeElement).toBe(entry);
    expect(log.targets).toEqual([entry]);
    expect(screen.queryByRole('tab', { name: '대화' })).toBeNull();
    expect(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '뒤로' })).toBeTruthy();
  } finally {
    log.stop();
  }
});
