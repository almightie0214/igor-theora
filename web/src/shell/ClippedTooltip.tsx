import { useEffect, useLayoutEffect, useRef, useState } from 'react';

type ActiveTooltip = {
  readonly anchor: HTMLElement;
  readonly text: string;
  readonly source: 'pointer' | 'focus';
};

const HOVER_DELAY_MS = 300;
const SKIP_TARGET = 'input,textarea,select,[contenteditable],[role="tooltip"]';
const POINTER_BOUNDARY = 'td,th,li,tr,section,article,main,nav,header,aside';
const FOCUS_CONTAINER = 'a,button,summary,[role="button"],[role="link"],[role="option"],[role="menuitem"],[role="tab"],[role="treeitem"]';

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

function hasNativeTitle(el: Element): boolean {
  for (let cur: Element | null = el; cur; cur = cur.parentElement) {
    if (cur.getAttribute('title')?.trim()) return true;
  }
  return false;
}

function hasOtherTooltip(el: Element): boolean {
  if (document.querySelector('[role="tooltip"]:not([data-clipped-tooltip])')) return true;
  for (let cur: Element | null = el; cur; cur = cur.parentElement) {
    const ids = cur.getAttribute('aria-describedby')?.trim();
    if (!ids) continue;
    for (const id of ids.split(/\s+/)) {
      const tip = document.getElementById(id);
      if (tip?.getAttribute('role') === 'tooltip' && !tip.hasAttribute('data-clipped-tooltip')) return true;
    }
  }
  return false;
}

function findPointerClipped(target: EventTarget | null): HTMLElement | null {
  if (!(target instanceof Element) || target.closest(SKIP_TARGET)) return null;
  for (let cur: Element | null = target; cur instanceof HTMLElement; cur = cur.parentElement) {
    if (cur.classList.contains('console-shell') || cur === document.body) break;
    if (isEllipsisClipped(cur)) return cur;
    if (cur.matches(POINTER_BOUNDARY)) break;
  }
  return null;
}

function findFocusClipped(target: EventTarget | null): HTMLElement | null {
  if (!(target instanceof HTMLElement) || target.closest(SKIP_TARGET)) return null;
  if (isEllipsisClipped(target)) return target;
  if (!target.matches(FOCUS_CONTAINER)) return null;
  for (const child of target.querySelectorAll<HTMLElement>('*')) {
    if (isEllipsisClipped(child)) return child;
  }
  return null;
}

function eligibleNode(node: HTMLElement | null): { anchor: HTMLElement; text: string } | null {
  if (!node || !node.isConnected || hasNativeTitle(node) || hasOtherTooltip(node)) return null;
  const text = node.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  return text ? { anchor: node, text } : null;
}

function placeTooltip(anchor: HTMLElement, tip: HTMLElement) {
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

function installClippedTooltip(onChange: (next: ActiveTooltip | null) => void): () => void {
  let active: ActiveTooltip | null = null;
  let pending: HTMLElement | null = null;
  let timer: number | null = null;
  let pointerPressing = false;

  const clearTimer = () => {
    if (timer !== null) { window.clearTimeout(timer); timer = null; }
    pending = null;
  };
  const clear = () => {
    clearTimer();
    observer.disconnect();
    if (active) { active = null; onChange(null); }
  };
  const observer = new MutationObserver(() => {
    const tracked = active?.anchor ?? pending;
    if (!tracked || !tracked.isConnected || hasOtherTooltip(tracked)) clear();
  });
  const watch = () => observer.observe(document.body, {
    childList: true, subtree: true, attributes: true, attributeFilter: ['role', 'aria-describedby'],
  });
  const show = (next: ActiveTooltip) => {
    clearTimer();
    active = next;
    watch();
    onChange(next);
  };
  const onPointerOver = (event: PointerEvent) => {
    if (event.pointerType === 'touch') return;
    const found = eligibleNode(findPointerClipped(event.target));
    if (!found) {
      clearTimer();
      if (active?.source === 'pointer') clear();
      else if (!active) observer.disconnect();
      return;
    }
    if (pending === found.anchor || (active?.source === 'pointer' && active.anchor === found.anchor)) return;
    clearTimer();
    if (active?.source === 'pointer') { active = null; onChange(null); }
    pending = found.anchor;
    watch();
    timer = window.setTimeout(() => {
      const node = pending;
      timer = null;
      pending = null;
      const fresh = eligibleNode(node && isEllipsisClipped(node) ? node : null);
      if (fresh) show({ ...fresh, source: 'pointer' });
      else if (!active) observer.disconnect();
    }, HOVER_DELAY_MS);
  };
  const onPointerOut = (event: PointerEvent) => {
    const tracked = pending ?? (active?.source === 'pointer' ? active.anchor : null);
    if (!tracked) return;
    if (event.relatedTarget instanceof Node && tracked.contains(event.relatedTarget)) return;
    clearTimer();
    if (active?.source === 'pointer') clear();
    else if (!active) observer.disconnect();
  };
  const onPointerDown = () => { pointerPressing = true; clear(); };
  const onPointerEnd = () => { pointerPressing = false; };
  const onFocusIn = (event: FocusEvent) => {
    if (pointerPressing) return;
    const found = eligibleNode(findFocusClipped(event.target));
    if (!found) { if (active?.source === 'focus') clear(); return; }
    show({ ...found, source: 'focus' });
  };
  const onFocusOut = () => { if (active?.source === 'focus') clear(); };
  const onKeyDown = (event: KeyboardEvent) => {
    pointerPressing = false;
    if (event.key === 'Escape') clear();
  };

  document.addEventListener('pointerover', onPointerOver);
  document.addEventListener('pointerout', onPointerOut);
  document.addEventListener('pointerdown', onPointerDown, true);
  window.addEventListener('pointerup', onPointerEnd, true);
  window.addEventListener('pointercancel', onPointerEnd, true);
  document.addEventListener('focusin', onFocusIn);
  document.addEventListener('focusout', onFocusOut);
  document.addEventListener('keydown', onKeyDown, true);
  document.addEventListener('scroll', clear, true);
  window.addEventListener('blur', clear);
  window.addEventListener('resize', clear);
  return () => {
    clear();
    document.removeEventListener('pointerover', onPointerOver);
    document.removeEventListener('pointerout', onPointerOut);
    document.removeEventListener('pointerdown', onPointerDown, true);
    window.removeEventListener('pointerup', onPointerEnd, true);
    window.removeEventListener('pointercancel', onPointerEnd, true);
    document.removeEventListener('focusin', onFocusIn);
    document.removeEventListener('focusout', onFocusOut);
    document.removeEventListener('keydown', onKeyDown, true);
    document.removeEventListener('scroll', clear, true);
    window.removeEventListener('blur', clear);
    window.removeEventListener('resize', clear);
  };
}

/** One shell-level delegated tooltip for text nodes actually clipped by CSS ellipsis. */
export function ClippedTooltip() {
  const [active, setActive] = useState<ActiveTooltip | null>(null);
  const tipRef = useRef<HTMLDivElement>(null);

  useEffect(() => installClippedTooltip(setActive), []);
  useLayoutEffect(() => {
    if (!active || !tipRef.current) return;
    if (!active.anchor.isConnected || hasOtherTooltip(active.anchor)) return;
    placeTooltip(active.anchor, tipRef.current);
  }, [active]);

  if (!active) return null;
  return <div ref={tipRef} role="tooltip" data-clipped-tooltip="" className="control-tooltip shell-clipped-tooltip">
    {active.text}
  </div>;
}
