import { useLayoutEffect, useRef } from 'react';
import type { RefObject, UIEvent } from 'react';

/** The collection mounts after its parent. Keep the saved position until the
 * real, visible table exists instead of consuming it against an empty box. */
export function useMarkdownScroll(ref: RefObject<HTMLDivElement | null>, positions: Map<string, number>, key: string) {
  const pending = useRef(false);
  useLayoutEffect(() => {
    const box = ref.current;
    if (!box) return;
    const position = positions.get(key) ?? 0;
    pending.current = true;
    const restore = () => {
      if (!box.isConnected || !box.checkVisibility() || !box.querySelector('thead th')) return;
      box.scrollLeft = position;
      pending.current = false;
      mutations.disconnect(); resize.disconnect();
    };
    const mutations = new MutationObserver(restore), resize = new ResizeObserver(restore);
    mutations.observe(box, { childList: true, subtree: true, attributes: true, attributeFilter: ['style'] });
    resize.observe(box);
    restore();
    return () => {
      // Native scroll events are frame-coalesced; capture a last move before detachment.
      if (!pending.current && box.isConnected) positions.set(key, box.scrollLeft);
      mutations.disconnect(); resize.disconnect(); pending.current = false;
    };
  }, [ref, positions, key]);
  return (event: UIEvent<HTMLDivElement>) => {
    if (!pending.current && event.currentTarget.isConnected) positions.set(key, event.currentTarget.scrollLeft);
  };
}
