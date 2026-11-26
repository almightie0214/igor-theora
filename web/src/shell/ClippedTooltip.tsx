import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

type ActiveTooltip = {
  readonly anchor: HTMLElement;
  readonly text: string;
  readonly source: 'pointer' | 'focus';
};

type FocusSession = {
  readonly owner: HTMLElement;
  readonly anchor: HTMLElement;
};

type TooltipController = {
  clear: () => void;
  hideDisplay: () => void;
  dispose: () => void;
};

type ListenerEntry = readonly [EventTarget, string, EventListener, boolean];

const HOVER_DELAY_MS = 300;
const SKIP_TARGET = 'input,textarea,select,[contenteditable],[role="tooltip"]';
const POINTER_BOUNDARY = 'td,th,li,tr,section,article,main,nav,header,aside';
const FOCUS_CONTAINER = [
  'a', 'button', 'summary', '[role="button"]', '[role="link"]', '[role="option"]',
  '[role="menuitem"]', '[role="menuitemradio"]', '[role="menuitemcheckbox"]',
  '[role="tab"]', '[role="treeitem"]', '[role="gridcell"]', '[role="rowheader"]',
  '[role="columnheader"]', '[role="cell"]',
].join(',');
const CLIP_OVERFLOW = new Set(['hidden', 'clip', 'auto', 'scroll']);

function isEllipsisClipped(el: HTMLElement): boolean {
  const horiz = el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1;
  const vert = el.clientHeight > 0 && el.scrollHeight > el.clientHeight + 1;
  if (!horiz && !vert) return false;
  const style = getComputedStyle(el);
  const ox = style.overflowX || style.overflow;
  const oy = style.overflowY || style.overflow;
  if (horiz && style.textOverflow === 'ellipsis' && (ox === 'hidden' || ox === 'clip')) {
    return true;
  }
  const clamp = style.webkitLineClamp;
  return vert && (oy === 'hidden' || oy === 'clip') && clamp !== '' && clamp !== 'none';
}

function hasAncestorTitle(el: Element): boolean {
  for (let cur: Element | null = el; cur; cur = cur.parentElement) {
    if (cur.getAttribute('title')?.trim()) return true;
  }
  return false;
}

function hasNativeTitle(el: Element): boolean {
  if (hasAncestorTitle(el)) return true;
  for (const child of el.querySelectorAll('[title]')) {
    if (child.getAttribute('title')?.trim()) return true;
  }
  return false;
}

function describedByOtherTooltip(el: Element): boolean {
  const ids = el.getAttribute('aria-describedby')?.trim();
  if (!ids) return false;
  for (const id of ids.split(/\s+/)) {
    const tip = document.getElementById(id);
    if (tip?.getAttribute('role') === 'tooltip' && !tip.hasAttribute('data-clipped-tooltip')) return true;
  }
  return false;
}

function hasOtherTooltip(el: Element): boolean {
  if (document.querySelector('[role="tooltip"]:not([data-clipped-tooltip])')) return true;
  for (let cur: Element | null = el; cur; cur = cur.parentElement) {
    if (describedByOtherTooltip(cur)) return true;
  }
  for (const child of el.querySelectorAll('[aria-describedby]')) {
    if (describedByOtherTooltip(child)) return true;
  }
  return false;
}

function intersects(a: DOMRect, b: { left: number; right: number; top: number; bottom: number }): boolean {
  return a.bottom > b.top && a.top < b.bottom && a.right > b.left && a.left < b.right;
}

function clipsAncestor(cur: Element, rect: DOMRect): boolean {
  const style = getComputedStyle(cur);
  const ox = style.overflowX || style.overflow;
  const oy = style.overflowY || style.overflow;
  if (!CLIP_OVERFLOW.has(ox) && !CLIP_OVERFLOW.has(oy)) return false;
  const box = cur.getBoundingClientRect();
  return (box.width > 0 || box.height > 0) && !intersects(rect, box);
}

function isAnchorVisible(el: HTMLElement): boolean {
  if (!el.isConnected) return false;
  if (typeof el.checkVisibility === 'function' && !el.checkVisibility()) return false;
  const rect = el.getBoundingClientRect();
  if (rect.width === 0 && rect.height === 0) return el.clientWidth > 0 || el.clientHeight > 0;
  if (!intersects(rect, { left: 0, right: window.innerWidth, top: 0, bottom: window.innerHeight })) return false;
  for (let cur = el.parentElement; cur && cur !== document.body; cur = cur.parentElement) {
    if (clipsAncestor(cur, rect)) return false;
  }
  return true;
}

function eligibleNode(node: HTMLElement | null): { anchor: HTMLElement; text: string } | null {
  if (!node || !node.isConnected || hasNativeTitle(node) || hasOtherTooltip(node)) return null;
  const text = node.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  return text ? { anchor: node, text } : null;
}

function findPointerClipped(target: EventTarget | null): HTMLElement | null {
  if (!(target instanceof Element) || target.closest(SKIP_TARGET) || hasAncestorTitle(target)) return null;
  for (let cur: Element | null = target; cur instanceof HTMLElement; cur = cur.parentElement) {
    if (cur.classList.contains('console-shell') || cur === document.body) break;
    if (isEllipsisClipped(cur)) return cur;
    if (cur.matches(POINTER_BOUNDARY)) break;
  }
  return null;
}

function findFocusEligible(target: EventTarget | null): { anchor: HTMLElement; text: string } | null {
  if (!(target instanceof HTMLElement) || target.closest(SKIP_TARGET) || hasAncestorTitle(target)) return null;
  if (isEllipsisClipped(target)) return eligibleNode(target);
  if (!target.matches(FOCUS_CONTAINER)) return null;
  for (const child of target.querySelectorAll<HTMLElement>('*')) {
    if (!isEllipsisClipped(child)) continue;
    const found = eligibleNode(child);
    if (found) return found;
  }
  return null;
}

function placeTooltip(anchor: HTMLElement, tip: HTMLElement) {
  tip.style.left = '0px';
  tip.style.top = '0px';
  const rect = anchor.getBoundingClientRect();
  const size = tip.getBoundingClientRect();
  const margin = 8, gap = 6;
  const maxLeft = Math.max(margin, window.innerWidth - size.width - margin);
  const left = Math.min(Math.max(margin, rect.left + rect.width / 2 - size.width / 2), maxLeft);
  const above = rect.top - size.height - gap;
  const maxTop = Math.max(margin, window.innerHeight - size.height - margin);
  const top = above >= margin ? above : Math.min(rect.bottom + gap, maxTop);
  tip.style.left = `${Math.round(left)}px`;
  tip.style.top = `${Math.round(top)}px`;
}

function bindListeners(entries: readonly ListenerEntry[]): () => void {
  for (const [target, type, handler, capture] of entries) target.addEventListener(type, handler, capture);
  return () => {
    for (const [target, type, handler, capture] of entries) target.removeEventListener(type, handler, capture);
  };
}

function visibleFocusDisplay(session: FocusSession): ActiveTooltip | null {
  if (!isEllipsisClipped(session.anchor) || !isAnchorVisible(session.anchor)) return null;
  const fresh = eligibleNode(session.anchor);
  return fresh ? { ...fresh, source: 'focus' } : null;
}

function installClippedTooltip(
  onChange: (next: ActiveTooltip | null) => void,
  onReposition: (anchor: HTMLElement) => void,
): TooltipController {
  let active: ActiveTooltip | null = null;
  let focusSession: FocusSession | null = null;
  let pending: HTMLElement | null = null;
  let timer: number | null = null;
  let pointerPressing = false;

  const observer = new MutationObserver(() => handleMutation());
  const syncObserver = () => {
    if (active || pending || focusSession) {
      observer.observe(document.body, {
        childList: true, subtree: true, attributes: true, attributeFilter: ['role', 'aria-describedby'],
      });
    } else observer.disconnect();
  };
  const hideDisplay = () => { if (active) { active = null; onChange(null); } syncObserver(); };
  const clearTimer = () => { if (timer !== null) { window.clearTimeout(timer); timer = null; } pending = null; syncObserver(); };
  const clearFocus = () => { focusSession = null; if (active?.source === 'focus') hideDisplay(); else syncObserver(); };
  const clear = () => { clearTimer(); focusSession = null; hideDisplay(); };
  const setDisplay = (next: ActiveTooltip) => { clearTimer(); active = next; syncObserver(); onChange(next); };

  const syncFocus = () => {
    if (!focusSession) return;
    if (!focusSession.owner.isConnected || !focusSession.anchor.isConnected) { clearFocus(); return; }
    const next = visibleFocusDisplay(focusSession);
    if (!next) { if (active?.source === 'focus') hideDisplay(); return; }
    if (active?.source === 'focus' && active.anchor === next.anchor && active.text === next.text) {
      onReposition(next.anchor);
      return;
    }
    setDisplay(next);
  };
  const handleMutation = () => {
    if (pending && (!pending.isConnected || hasOtherTooltip(pending))) clearTimer();
    if (active?.source === 'pointer' && (!active.anchor.isConnected || hasOtherTooltip(active.anchor))) hideDisplay();
    if (!focusSession) return;
    if (!focusSession.owner.isConnected || !focusSession.anchor.isConnected) clearFocus();
    else if (active?.source === 'focus' && hasOtherTooltip(focusSession.anchor)) hideDisplay();
  };
  const onPointerOver = (event: PointerEvent) => {
    if (event.pointerType === 'touch') return;
    const found = eligibleNode(findPointerClipped(event.target));
    if (!found) { clearTimer(); if (active?.source === 'pointer') hideDisplay(); return; }
    if (pending === found.anchor || (active?.source === 'pointer' && active.anchor === found.anchor)) return;
    clearTimer();
    if (active?.source === 'pointer') hideDisplay();
    pending = found.anchor;
    syncObserver();
    timer = window.setTimeout(() => {
      const node = pending; timer = null; pending = null;
      const fresh = eligibleNode(node && isEllipsisClipped(node) && isAnchorVisible(node) ? node : null);
      if (fresh) setDisplay({ ...fresh, source: 'pointer' });
      else syncObserver();
    }, HOVER_DELAY_MS);
  };
  const onPointerOut = (event: PointerEvent) => {
    const tracked = pending ?? (active?.source === 'pointer' ? active.anchor : null);
    if (!tracked || (event.relatedTarget instanceof Node && tracked.contains(event.relatedTarget))) return;
    clearTimer();
    if (active?.source === 'pointer') hideDisplay();
  };
  const onFocusIn = (event: FocusEvent) => {
    if (pointerPressing) return;
    const found = findFocusEligible(event.target);
    if (!found || !(event.target instanceof HTMLElement)) { clearFocus(); return; }
    focusSession = { owner: event.target, anchor: found.anchor };
    syncObserver();
    syncFocus();
  };
  const onFocusOut = (event: FocusEvent) => {
    if (!focusSession) return;
    if (event.relatedTarget instanceof Node && focusSession.owner.contains(event.relatedTarget)) return;
    clearFocus();
  };
  const onLayoutChange = () => { clearTimer(); if (active?.source === 'pointer') hideDisplay(); syncFocus(); };
  const unbind = bindListeners([
    [document, 'pointerover', onPointerOver as EventListener, false],
    [document, 'pointerout', onPointerOut as EventListener, false],
    [document, 'pointerdown', (() => { pointerPressing = true; clear(); }) as EventListener, true],
    [window, 'pointerup', (() => { pointerPressing = false; }) as EventListener, true],
    [window, 'pointercancel', (() => { pointerPressing = false; }) as EventListener, true],
    [document, 'focusin', onFocusIn as EventListener, false],
    [document, 'focusout', onFocusOut as EventListener, false],
    [document, 'keydown', ((e: KeyboardEvent) => { pointerPressing = false; if (e.key === 'Escape') clear(); }) as EventListener, true],
    [document, 'scroll', onLayoutChange as EventListener, true],
    [window, 'blur', clear as EventListener, false],
    [window, 'resize', onLayoutChange as EventListener, false],
  ]);
  return { clear, hideDisplay, dispose: () => { clear(); unbind(); } };
}

/** One shell-level delegated tooltip for text nodes actually clipped by CSS ellipsis. */
export function ClippedTooltip() {
  const [active, setActive] = useState<ActiveTooltip | null>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const controllerRef = useRef<TooltipController | null>(null);

  useEffect(() => {
    const controller = installClippedTooltip(setActive, anchor => {
      if (tipRef.current) placeTooltip(anchor, tipRef.current);
    });
    controllerRef.current = controller;
    return () => {
      controllerRef.current = null;
      controller.dispose();
    };
  }, []);

  useLayoutEffect(() => {
    if (!active || !tipRef.current) return;
    if (!active.anchor.isConnected) { controllerRef.current?.clear(); return; }
    if (hasOtherTooltip(active.anchor) || !isAnchorVisible(active.anchor)) {
      if (active.source === 'focus') controllerRef.current?.hideDisplay();
      else controllerRef.current?.clear();
      return;
    }
    placeTooltip(active.anchor, tipRef.current);
  }, [active]);

  if (!active) return null;
  return createPortal(
    <div ref={tipRef} role="tooltip" data-clipped-tooltip="" data-react-aria-top-layer=""
      className="control-tooltip shell-clipped-tooltip">
      {active.text}
    </div>,
    document.body,
  );
}
