import type { Page } from '@playwright/test';
import { expect } from './test';

export type ReturnEventKind = 'return:start' | 'pending:focusin' | 'return:end' | 'table:published' | 'board:focus';

export type ReturnEvent = {
  seq: number;
  kind: ReturnEventKind;
  url: string;
  tableVisible: boolean;
  rowCount: number;
  targetRowPresent: boolean;
  activeTag: string;
  activeLabel: string;
  detail: string;
};

export type ReturnObservation = {
  events: ReturnEvent[];
  pending: boolean;
  pointerdownDuringPending: number;
  keydownDuringPending: number;
  focusinDuringPending: number;
  boardFocusAfterEnd: number;
};

type ObserverWindow = Window & {
  __returnObs?: {
    state: ReturnObservation;
    targetKey: string;
    lastEndSeq: number;
    publishedRecorded: boolean;
    reset: (targetKey: string) => void;
  };
};

/**
 * Browser-side script installed before app scripts run. Every wrapped DOM method
 * forwards its original arguments and return value unchanged without adding delays,
 * altering publication order, or faking DOM.
 */
function browserReturnObserverInit() {
  const state: ReturnObservation = {
    events: [], pending: false,
    pointerdownDuringPending: 0, keydownDuringPending: 0, focusinDuringPending: 0, boardFocusAfterEnd: 0,
  };
  let seq = 0, lastPointerFn: EventListenerOrEventListenerObject | null = null;
  let activeCancel: EventListenerOrEventListenerObject | null = null;
  const statusTable = () => document.querySelector<HTMLElement>('.table-scroll[aria-label*="Task 보드"]');
  const nodeLabel = (node: HTMLElement | null) => {
    if (!node) return '';
    const own = node.getAttribute('aria-label') || (node.textContent || '').trim();
    const label = !own ? node.closest('label')?.textContent?.trim() || '' : own;
    return label.slice(0, 40);
  };
  const snapshot = () => {
    const table = statusTable();
    const tableVisible = Boolean(table && table.checkVisibility({ visibilityProperty: true }));
    const rows = table ? [...table.querySelectorAll<HTMLElement>('tbody tr[data-key]')] : [];
    const targetRowPresent = Boolean(holder.targetKey && tableVisible && rows.some(
      row => row.querySelector<HTMLElement>('[data-board-key]')?.dataset.boardKey === holder.targetKey,
    ));
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    return {
      url: location.pathname + location.search, tableVisible, rowCount: rows.length,
      targetRowPresent, activeTag: active ? active.tagName : '', activeLabel: nodeLabel(active),
    };
  };
  const record = (kind: ReturnEventKind, detail: string) => state.events.push({ seq: ++seq, kind, ...snapshot(), detail });
  const holder = {
    state, targetKey: '', lastEndSeq: 0, publishedRecorded: false,
    reset(targetKey: string) {
      state.events.length = 0;
      state.pointerdownDuringPending = 0; state.keydownDuringPending = 0;
      state.focusinDuringPending = 0; state.boardFocusAfterEnd = 0;
      holder.targetKey = targetKey; holder.lastEndSeq = 0; holder.publishedRecorded = false;
    },
  };
  (window as ObserverWindow).__returnObs = holder;

  const origAdd = Document.prototype.addEventListener;
  const origRemove = Document.prototype.removeEventListener;
  const origFocus = HTMLElement.prototype.focus;
  const isCapture = (options?: boolean | AddEventListenerOptions) =>
    typeof options === 'boolean' ? options : Boolean(options && options.capture);

  Document.prototype.addEventListener = function (type: string, listener: EventListenerOrEventListenerObject, options?: boolean | AddEventListenerOptions) {
    if (this === document && isCapture(options) && listener) {
      if (type === 'pointerdown') lastPointerFn = listener;
      else if (type === 'keydown' && listener === lastPointerFn) {
        activeCancel = listener; state.pending = true; holder.publishedRecorded = false;
        record('return:start', 'pending');
      }
    }
    return origAdd.call(this, type, listener, options);
  };
  Document.prototype.removeEventListener = function (type: string, listener: EventListenerOrEventListenerObject, options?: boolean | AddEventListenerOptions) {
    if (this === document && isCapture(options) && type === 'pointerdown' && listener === activeCancel) {
      activeCancel = null; state.pending = false; record('return:end', 'cleared'); holder.lastEndSeq = seq;
    }
    return origRemove.call(this, type, listener, options);
  };
  HTMLElement.prototype.focus = function (options?: FocusOptions) {
    if (holder.lastEndSeq > 0 && !state.pending && this.closest('.table-scroll[aria-label*="Task 보드"]')) {
      state.boardFocusAfterEnd++;
      record('board:focus', this.getAttribute('data-key') || this.className);
    }
    return origFocus.call(this, options);
  };

  origAdd.call(document, 'pointerdown', () => { if (state.pending) state.pointerdownDuringPending++; }, true);
  origAdd.call(document, 'keydown', () => { if (state.pending) state.keydownDuringPending++; }, true);
  origAdd.call(document, 'focusin', (event: Event) => {
    if (!state.pending) return;
    state.focusinDuringPending++;
    record('pending:focusin', nodeLabel(event.target instanceof HTMLElement ? event.target : null));
  }, true);

  new MutationObserver(() => {
    if (holder.publishedRecorded || !holder.targetKey) return;
    const snap = snapshot();
    if (snap.tableVisible && snap.rowCount > 0 && snap.targetRowPresent) {
      holder.publishedRecorded = true; record('table:published', holder.targetKey);
    }
  }).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['style', 'hidden', 'inert'] });
}

export async function installReturnObserver(page: Page) {
  await page.addInitScript(browserReturnObserverInit);
}

export async function resetReturnObservation(page: Page, targetKey: string) {
  await page.evaluate(key => {
    (window as ObserverWindow).__returnObs?.reset(key);
  }, targetKey);
}

export async function readReturnObservation(page: Page): Promise<ReturnObservation> {
  return page.evaluate(() => {
    const state = (window as ObserverWindow).__returnObs?.state;
    if (!state) throw new Error('Return observer is not installed');
    return { ...state, events: [...state.events] };
  });
}

export async function activeElementSummary(page: Page) {
  return page.evaluate(() => {
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!active) return { tag: '', label: '', text: '', boardKey: null as string | null, rowKey: null as string | null, isTableScroll: false };
    const keyNode = active.querySelector<HTMLElement>('[data-board-key]') || active.closest<HTMLElement>('[data-board-key]');
    const row = active.closest<HTMLElement>('tr[data-key]');
    const ownText = (active.textContent || '').trim();
    const text = (ownText || active.closest('label')?.textContent?.trim() || '').slice(0, 60);
    return {
      tag: active.tagName,
      label: active.getAttribute('aria-label') || '',
      text,
      boardKey: keyNode ? keyNode.dataset.boardKey || null : null,
      rowKey: row ? row.dataset.key || null : null,
      isTableScroll: active.matches('.table-scroll[aria-label*="Task 보드"]'),
    };
  });
}

async function installPendingReturnRoutes(page: Page) {
  let includePeer = true;
  let projectsRefetchedWithoutPeer = false;
  let holdSearch = false;
  let searchHeld = false;
  let inFlightSearches = 0;
  let releaseSearch!: () => void;
  const searchGate = new Promise<void>(resolve => { releaseSearch = resolve; });
  const isSearchRequest = (url: string) => new URL(url).pathname === '/api/project-search';

  page.on('request', req => { if (isSearchRequest(req.url())) inFlightSearches++; });
  page.on('requestfinished', req => { if (isSearchRequest(req.url())) inFlightSearches = Math.max(0, inFlightSearches - 1); });
  page.on('requestfailed', req => { if (isSearchRequest(req.url())) inFlightSearches = Math.max(0, inFlightSearches - 1); });

  const peerEventsFinished = page.waitForEvent('requestfinished', req => {
    const url = new URL(req.url());
    return url.pathname === '/events' && url.searchParams.get('project') === 'peer-source';
  });

  await page.route('**/api/projects', async route => {
    const response = await route.fetch();
    const json = await response.json() as { projects: { id: string; name: string }[] };
    if (includePeer) {
      await route.fulfill({
        response,
        json: { ...json, projects: [...json.projects, { id: 'peer-source', name: 'Peer Source' }] },
      });
      return;
    }
    projectsRefetchedWithoutPeer = true;
    await route.fulfill({ response, json });
  });

  await page.route('**/events*', async route => {
    const url = new URL(route.request().url());
    if (url.searchParams.get('project') !== 'peer-source') {
      await route.continue();
      return;
    }
    const body = {
      sources: [{
        project: 'peer-source',
        current: false,
        after: 1,
        snapshot: {
          project: { id: 'peer-source', name: 'Peer Source', prefix: 'PR' },
          tasks: [],
          graph_tasks: [],
          goals: [],
          execution: { available: false, generation: 1 },
        },
      }],
    };
    await route.fulfill({
      contentType: 'text/event-stream',
      body: `retry: 60000\nevent: base\ndata: ${JSON.stringify(body)}\n\n`,
    });
  });

  await page.route('**/api/project-search*', async route => {
    if (holdSearch) {
      searchHeld = true;
      await searchGate;
    }
    await route.continue();
  });

  return {
    dropPeer: () => { includePeer = false; },
    isRefetched: () => projectsRefetchedWithoutPeer,
    armSearchGate: () => { holdSearch = true; },
    isSearchHeld: () => searchHeld,
    inFlightSearches: () => inFlightSearches,
    peerEventsFinished,
    releaseSearch,
  };
}

async function reconnectEventsViaVisibility(page: Page) {
  await page.evaluate(() => {
    const descriptor = Object.getOwnPropertyDescriptor(Document.prototype, 'hidden');
    try {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
      document.dispatchEvent(new Event('visibilitychange'));
    } finally {
      if (descriptor) Object.defineProperty(document, 'hidden', descriptor);
      else Reflect.deleteProperty(document, 'hidden');
    }
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

/**
 * Configures a real board → workspace Task detail → board return where the
 * returning board's StatusBoard Activity stays hidden until the real fixture
 * /api/project-search response arrives. Because PublishedTable has not run yet,
 * ScreenReturn genuinely stays pending across the async boundary (not empty-rows
 * fallback).
 */
export async function preparePendingBoardReturn(page: Page, query = 'Task') {
  await page.setViewportSize({ width: 1440, height: 320 });
  await installReturnObserver(page);
  const routes = await installPendingReturnRoutes(page);

  await page.goto(`/tasks?view=status&q=${encodeURIComponent(query)}`);
  const table = page.getByRole('grid', { name: 'Task 보드' });
  const firstRow = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
  const status = page.locator('.board-content > [role="status"]');
  await routes.peerEventsFinished;
  await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
  await expect.poll(routes.inFlightSearches).toBe(0);
  await expect(firstRow).toBeVisible();
  await expect(status).toHaveText('');
  await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => resolve())));
  await expect.poll(routes.inFlightSearches).toBe(0);
  await expect(status).toHaveText('');
  await expect(firstRow).toBeVisible();
  const boardKey = await firstRow.locator('[data-board-key]').getAttribute('data-board-key');
  if (!boardKey) throw new Error('Expected board task row to carry data-board-key');

  const scrollBeforeLeave = await page.evaluate(() => {
    const content = document.querySelector<HTMLElement>('.board-content');
    const row = document.querySelector<HTMLElement>('.table-scroll[aria-label*="Task 보드"] tbody tr[data-key]');
    if (!content || !row) throw new Error('Missing board content or task row');
    (window as Window & { __savedRow?: HTMLElement }).__savedRow = row;
    const maxScroll = Math.max(0, content.scrollHeight - content.clientHeight);
    content.scrollTop = Math.min(48, maxScroll);
    return { scrollTop: content.scrollTop, maxScroll };
  });

  await firstRow.click();
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(detail).toBeVisible();

  routes.dropPeer();
  await reconnectEventsViaVisibility(page);
  await expect.poll(routes.isRefetched).toBe(true);
  await expect(detail).toBeVisible();

  routes.armSearchGate();
  await resetReturnObservation(page, boardKey);

  await detail.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/tasks\\?view=status&q=${query}$`));
  await expect.poll(routes.isSearchHeld).toBe(true);

  return {
    table,
    boardKey,
    scrollBeforeLeave,
    releaseSearch: routes.releaseSearch,
    oldRowConnected: () => page.evaluate(() => Boolean((window as Window & { __savedRow?: HTMLElement }).__savedRow?.isConnected)),
    boardScrollTop: () => page.evaluate(() => document.querySelector<HTMLElement>('.board-content')?.scrollTop ?? -1),
  };
}

type SseTask = {
  id: string;
  goal: string;
  seq: number;
  goal_seq: number;
  goal_title: string;
  title: string;
  status: string;
  execution?: { active?: boolean };
};

const fixtureSseTasks: readonly SseTask[] = [
  {
    id: 'board-states',
    goal: 'theora-uicheck-board',
    seq: 1,
    goal_seq: 1,
    goal_title: '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture',
    title: '보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목',
    status: 'running',
    execution: { active: true },
  },
  {
    id: 'failed-row',
    goal: 'theora-uicheck-board',
    seq: 3,
    goal_seq: 1,
    goal_title: '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture',
    title: 'gate 실패로 막힌 행이 실패 사유와 함께 보이는 세 번째 Task 제목',
    status: 'blocked',
  },
  {
    id: 'waiting-row',
    goal: 'theora-uicheck-board',
    seq: 4,
    goal_seq: 1,
    goal_title: '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture',
    title: '선행이 끝나기를 기다리는 행이 대기 상태로 보이는 네 번째 Task 제목',
    status: 'pending',
  },
];

/**
 * Sets up a controlled SSE stream over the real fixture project so removed-row,
 * empty-list, and post-completion late-SSE boundaries can be tested deterministically
 * while detail API calls still hit the real fixture server.
 */
export async function setupControlledBoardSse(page: Page) {
  await page.setViewportSize({ width: 1440, height: 900 });
  await installReturnObserver(page);

  let projectId = '';
  let projectName = '';
  await page.route('**/api/projects', async route => {
    const response = await route.fetch();
    const json = await response.json() as { projects: { id: string; name: string }[] };
    projectId = json.projects[0]?.id ?? '';
    projectName = json.projects[0]?.name ?? 'Fixture';
    await route.fulfill({ response, json });
  });

  const queue: { payload: () => Record<string, unknown>; resolve: () => void }[] = [];
  let waitNext: (() => void) | null = null;
  let connections = 0;

  await page.route('**/events*', async route => {
    const connection = ++connections;
    if (connection === 1) {
      const res = await route.fetch({ url: new URL('/api/projects', route.request().url()).href });
      const data = await res.json() as { projects: { id: string; name: string }[] };
      projectId = data.projects[0]?.id ?? '';
      projectName = data.projects[0]?.name ?? 'Fixture';
      const snapshot = {
        project: { id: projectId, name: projectName, prefix: 'G' },
        tasks: fixtureSseTasks,
        graph_tasks: [],
        goals: [{ id: 'theora-uicheck-board', seq: 1, title: fixtureSseTasks[0].goal_title, status: 'running', total: 3, done: 0 }],
        execution: { available: false, generation: 1 },
      };
      const base = { sources: [{ project: projectId, current: true, after: 1, snapshot }] };
      await route.fulfill({ contentType: 'text/event-stream', body: `retry: 40\nevent: base\ndata: ${JSON.stringify(base)}\n\n` });
      return;
    }
    while (!queue.length) await new Promise<void>(resolve => { waitNext = resolve; });
    const next = queue.shift()!;
    await route.fulfill({ contentType: 'text/event-stream', body: `retry: 40\nevent: rows\ndata: ${JSON.stringify(next.payload())}\n\n` });
    next.resolve();
  });

  const pushRows = (build: (id: string) => Record<string, unknown>) => new Promise<void>(resolve => {
    queue.push({ payload: () => build(projectId), resolve });
    const wake = waitNext;
    waitNext = null;
    wake?.();
  });

  return { tasks: fixtureSseTasks, pushRows };
}
