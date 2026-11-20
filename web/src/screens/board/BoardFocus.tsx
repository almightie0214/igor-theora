import { useLayoutEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { focusReady, focusVisible } from '../../shell/ScreenRegion';

type Focus = { node: HTMLElement; key?: string };
/** Collection descendants may commit after their parent. Recover only after actual removal. */
export function BoardFocus({ children }: { children: ReactNode }) {
  const root = useRef<HTMLDivElement>(null), saved = useRef<Focus | null>(null);
  useLayoutEffect(() => {
    const box = root.current;
    if (!box) return;
    const restore = () => {
      const previous = saved.current;
      if (!previous || !focusReady(box) || focusReady(previous.node)) return;
      const active = document.activeElement;
      const parked = active === box.querySelector('[role=grid]');
      if (active instanceof HTMLElement && active !== document.body && !parked && focusReady(active)) return;
      const same = [...box.querySelectorAll<HTMLElement>('tr[data-key]')].find(row => row.dataset.key === previous.key);
      saved.current = null;
      const target = [same?.querySelector<HTMLElement>('button'), same,
        box.querySelector<HTMLElement>('.table-group button'), box.querySelector<HTMLElement>('.table-scroll')].find(focusReady);
      focusVisible(target);
    };
    const moved = (event: FocusEvent) => {
      if (!(event.target instanceof Node) || !box.contains(event.target)) saved.current = null;
    };
    document.addEventListener('focusin', moved, true);
    const observer = new MutationObserver(restore);
    observer.observe(box, { childList: true, subtree: true, attributes: true, attributeFilter: ['disabled', 'hidden', 'inert'] });
    return () => { observer.disconnect(); document.removeEventListener('focusin', moved, true); saved.current = null; };
  }, []);
  return <div className="board-focus" ref={root} onFocusCapture={event => {
    const node = event.target;
    if (!(node instanceof HTMLElement)) return;
    if (node.matches('[role=grid]') && saved.current && !saved.current.node.isConnected) return;
    saved.current = { node, key: node.closest<HTMLElement>('tr[data-key]')?.dataset.key };
  }}>{children}</div>;
}
