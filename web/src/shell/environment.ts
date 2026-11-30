import { useCallback, useEffect, useLayoutEffect, useMemo, useSyncExternalStore } from 'react';

export function useMedia(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query]);
  const subscribe = useCallback((notify: () => void) => {
    media.addEventListener('change', notify);
    return () => media.removeEventListener('change', notify);
  }, [media]);
  return useSyncExternalStore(subscribe, () => media.matches);
}

/** One measurement owner for the shell and portalled surfaces. Zoom falls back to CSS. */
export function useViewport() {
  useEffect(() => {
    const view = window.visualViewport;
    const style = document.documentElement.style;
    const names = ['height', 'width', 'top', 'left'] as const;
    const clear = () => names.forEach(name => style.removeProperty(`--view-${name}`));
    const update = () => {
      clear();
      if (!view || view.scale !== 1) return;
      const values = [view.height, view.width, view.offsetTop, view.offsetLeft];
      if (!values.every(Number.isFinite) || view.height <= 0 || view.width <= 0 || view.offsetTop < 0 || view.offsetLeft < 0) return;
      names.forEach((name, index) => style.setProperty(`--view-${name}`, `${values[index]}px`));
    };
    update();
    window.addEventListener('resize', update);
    view?.addEventListener('resize', update);
    view?.addEventListener('scroll', update);
    return () => {
      window.removeEventListener('resize', update);
      view?.removeEventListener('resize', update);
      view?.removeEventListener('scroll', update);
      clear();
    };
  }, []);
}

export function readPreference(key: string) {
  try { return localStorage.getItem(key); } catch { return null; }
}
export function writePreference(key: string, value: string) {
  try { localStorage.setItem(key, value); return true; } catch { /* Keep the current page preference. */ return false; }
}

export type TextSize = 'compact' | 'roomy';
const textSizeKey = 'shell:text-size';
const textSizeListeners = new Set<() => void>();
// The choice this page keeps when the browser refuses to store it.
let unsavedTextSize: TextSize | null = null;

function currentTextSize(): TextSize {
  return (unsavedTextSize ?? readPreference(textSizeKey)) === 'roomy' ? 'roomy' : 'compact';
}
function subscribeTextSize(listener: () => void) {
  textSizeListeners.add(listener);
  return () => { textSizeListeners.delete(listener); };
}
export function setTextSize(next: TextSize) {
  unsavedTextSize = writePreference(textSizeKey, next) ? null : next;
  textSizeListeners.forEach(listener => listener());
}
export function useTextSize() {
  return useSyncExternalStore(subscribeTextSize, currentTextSize);
}
/** Compact is the default and leaves no attribute; static CSS reads `html[data-text-size]` (CSP allows no runtime styles). */
export function useTextSizeAttribute() {
  const size = useTextSize();
  useLayoutEffect(() => {
    const root = document.documentElement;
    if (size === 'roomy') root.dataset.textSize = size;
    else delete root.dataset.textSize;
    return () => { delete root.dataset.textSize; };
  }, [size]);
}

const OPEN_SURFACE_SELECTOR = '[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], dialog[open], [popover]';

function popoverOpen(popover: HTMLElement): boolean {
  if (typeof popover.showPopover === 'function') {
    try { return popover.matches(':popover-open'); } catch { return false; }
  }
  return popover.style.display !== '' && popover.style.display !== 'none';
}

function openSurfaceNode(node: HTMLElement): boolean {
  if (!node.isConnected || node.closest('[hidden],[inert]')) return false;
  for (let current: HTMLElement | null = node; current; current = current.parentElement) {
    if (current.hasAttribute('popover') && !popoverOpen(current)) return false;
    if (current.matches('dialog:not([open])') && !current.hasAttribute('popover')) return false;
  }
  return node.checkVisibility({ visibilityProperty: true });
}

export function hasOpenSurface(): boolean {
  return [...document.querySelectorAll<HTMLElement>(OPEN_SURFACE_SELECTOR)].some(openSurfaceNode);
}
