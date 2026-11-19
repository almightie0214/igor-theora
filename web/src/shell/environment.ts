import { useCallback, useEffect, useMemo, useSyncExternalStore } from 'react';

export function useMedia(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query]);
  const subscribe = useCallback((notify: () => void) => {
    media.addEventListener('change', notify);
    return () => media.removeEventListener('change', notify);
  }, [media]);
  return useSyncExternalStore(subscribe, () => media.matches);
}

export function editableField(target: Element | null): boolean {
  const field = target?.closest('input,textarea,[contenteditable]');
  if (!field || field.matches(':disabled,[readonly],[contenteditable=false]')) return false;
  if (field instanceof HTMLInputElement) {
    return !['range', 'checkbox', 'radio', 'submit', 'reset', 'button', 'file', 'hidden', 'color'].includes(field.type);
  }
  return true;
}

export function useEditing() {
  const subscribe = (notify: () => void) => {
    let live = true;
    const leaving = () => queueMicrotask(() => { if (live) notify(); });
    document.addEventListener('focusin', notify);
    document.addEventListener('focusout', leaving);
    return () => {
      live = false;
      document.removeEventListener('focusin', notify);
      document.removeEventListener('focusout', leaving);
    };
  };
  return useSyncExternalStore(subscribe, () => editableField(document.activeElement)
    || Boolean(document.activeElement?.closest('[data-shell-folded-nav]')));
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
  try { localStorage.setItem(key, value); } catch { /* Keep the current page preference. */ }
}
