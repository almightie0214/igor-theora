import type { Page } from '@playwright/test';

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
    const row = active.closest<HTMLElement>('tr[data-key]');
    const keyNode = active.closest<HTMLElement>('[data-board-key]') ?? (row ?? active).querySelector<HTMLElement>('[data-board-key]');
    const ownText = (active.textContent || '').trim();
    const text = (ownText || active.closest('label')?.textContent?.trim() || '').slice(0, 60);
    return {
      tag: active.tagName,
      label: active.getAttribute('aria-label') || '',
      text,
      boardKey: keyNode?.dataset.boardKey ?? null,
      rowKey: row?.dataset.key ?? null,
      isTableScroll: active.matches('.table-scroll[aria-label*="Task 보드"]'),
    };
  });
}
