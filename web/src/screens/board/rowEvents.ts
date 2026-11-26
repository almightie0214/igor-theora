import { useCallback, useLayoutEffect, useRef } from 'react';
import type { MouseEvent, PointerEvent } from 'react';
import type { Key, Selection } from 'react-aria-components';

const interactiveSelector = 'a,button,input,select,textarea,[role=slider]';

function isPlainRowPointer(event: PointerEvent<HTMLElement>, target: Element | null) {
  return event.pointerType === 'mouse' && event.button === 0
    && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey
    && !target?.closest(interactiveSelector);
}

type BoardRowEventArgs = {
  selectionActive: boolean;
  singleSelected: ReadonlySet<Key>;
  onSelectionChange: (keys: Selection) => void;
  onActivate: (key: Key) => void;
};

/** Shared pointer/click/double-click wiring for single-select Task boards so
 * clicking a row opens detail, re-clicking the selected row closes it, and
 * native/nested links or controls never trigger duplicate row activations. */
export function useBoardRowEvents({
  selectionActive, singleSelected, onSelectionChange, onActivate,
}: BoardRowEventArgs) {
  const mouse = useRef(false);
  const reclick = useRef('');
  const latest = useRef({ selectionActive, singleSelected, onSelectionChange, onActivate });
  useLayoutEffect(() => {
    latest.current = { selectionActive, singleSelected, onSelectionChange, onActivate };
  }, [selectionActive, singleSelected, onSelectionChange, onActivate]);
  useLayoutEffect(() => () => { mouse.current = false; reclick.current = ''; }, []);

  const handleSelection = useCallback((keys: Selection) => {
    const cur = latest.current;
    if (cur.selectionActive) { cur.onSelectionChange(keys); return; }
    if (!mouse.current || keys === 'all') return;
    const picked = [...keys][0];
    if (picked !== undefined) cur.onActivate(picked);
  }, []);

  const onPointerDownCapture = useCallback((event: PointerEvent<HTMLElement>) => {
    mouse.current = event.pointerType === 'mouse';
    const target = event.target instanceof Element ? event.target : null;
    const id = target?.closest<HTMLElement>('tr[data-key]')?.dataset.key ?? '';
    const active = latest.current;
    reclick.current = !active.selectionActive && isPlainRowPointer(event, target) && id && active.singleSelected.has(id)
      ? id : '';
  }, []);

  const onClickCapture = useCallback((event: MouseEvent<HTMLElement>) => {
    const id = reclick.current;
    reclick.current = '';
    if (!id || latest.current.selectionActive) return;
    const target = event.target instanceof Element ? event.target : null;
    if (target?.closest(interactiveSelector)) return;
    if (target?.closest<HTMLElement>('tr[data-key]')?.dataset.key === id) latest.current.onActivate(id);
  }, []);

  const clearMouse = useCallback(() => { mouse.current = false; }, []);
  const clearAll = useCallback(() => { mouse.current = false; reclick.current = ''; }, []);
  const onDoubleClickCapture = useCallback((event: MouseEvent<HTMLElement>) => {
    const target = event.target instanceof Element ? event.target : null;
    if (target?.closest('tr')?.querySelector('[data-board-key]') && !target.closest(interactiveSelector)) {
      event.stopPropagation();
    }
  }, []);

  return {
    handleSelection,
    containerProps: {
      onPointerDownCapture,
      onClickCapture,
      onPointerUpCapture: clearMouse,
      onPointerCancelCapture: clearAll,
      onKeyDownCapture: clearAll,
      onDoubleClickCapture,
    },
  };
}
