import { useCallback, useLayoutEffect, useRef } from 'react';
import type { FocusEvent } from 'react';
import { layoutTarget } from './LayoutFocus';
import { focusReady, focusVisible } from './ScreenRegion';

type PanelFocusArgs = {
  id: string | undefined;
  focusKey: string | undefined;
  overlay: boolean;
  keepListFocus?: boolean;
  detailReturnFocus?: () => HTMLElement | null;
  returnFocus?: () => HTMLElement | null;
};

function findPanelTitle(detail: HTMLDivElement | null, heading: HTMLHeadingElement | null): HTMLElement | null {
  if (focusReady(heading)) return heading;
  return [...detail?.querySelectorAll<HTMLElement>('[data-layout-focus="panel-title"]') ?? []]
    .find(focusReady) ?? null;
}

function focusZone(list: HTMLDivElement | null, detail: HTMLDivElement | null) {
  const active = document.activeElement;
  const usable = active instanceof HTMLElement && focusReady(active);
  const inList = usable && Boolean(list?.contains(active));
  const inDetail = usable && Boolean(detail?.contains(active));
  const outside = usable && active !== document.body && !inList && !inDetail;
  return { inList, inDetail, outside };
}

function resolveReturn(
  explicit: (() => HTMLElement | null) | undefined,
  fallback: (() => HTMLElement | null) | undefined,
  opener: HTMLElement | null,
  list: HTMLDivElement | null,
): HTMLElement | null {
  const replacement = explicit?.() ?? fallback?.();
  if (focusReady(replacement)) return replacement;
  if (focusReady(opener)) return opener;
  return list?.querySelector<HTMLElement>('[role=grid],.table-scroll') ?? list;
}

export function usePanelFocus({ id, focusKey, overlay, keepListFocus, detailReturnFocus, returnFocus }: PanelFocusArgs) {
  const list = useRef<HTMLDivElement>(null);
  const detail = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const entered = useRef<string | undefined>(undefined);
  const previousId = useRef<string | undefined>(undefined);
  const previousReturn = useRef<(() => HTMLElement | null) | undefined>(undefined);
  const previousKeepList = useRef(false);
  const currentKey = focusKey ?? id;

  const returnTarget = useCallback(
    (explicit?: () => HTMLElement | null) => resolveReturn(explicit, returnFocus, opener.current, list.current),
    [returnFocus],
  );

  useLayoutEffect(() => {
    const prevKey = entered.current;
    const prevReturn = previousReturn.current;
    const prevKeep = previousKeepList.current;
    entered.current = currentKey;
    previousId.current = id;
    previousReturn.current = detailReturnFocus;
    previousKeepList.current = Boolean(keepListFocus);
    if (prevKey === currentKey) return;

    const { inList, inDetail, outside } = focusZone(list.current, detail.current);
    if (outside) return;
    if (!id || (prevKeep && !keepListFocus && !overlay)) {
      if (!inList) focusVisible(returnTarget(prevReturn));
      return;
    }
    if (keepListFocus && !overlay && inList) return;
    if (!inDetail) focusVisible(findPanelTitle(detail.current, heading.current));
  }, [id, currentKey, overlay, keepListFocus, detailReturnFocus, returnTarget]);

  const onFocusCapture = (event: FocusEvent<HTMLDivElement>) => {
    if (event.target instanceof HTMLElement) opener.current = event.target;
  };
  const resolveLayout = (saved: { key: string }, root: HTMLDivElement) => {
    const samePanel = previousId.current === id;
    if (samePanel) {
      const preserved = layoutTarget(root, saved.key);
      if (preserved) return preserved;
    }
    if (id && (!previousKeepList.current || keepListFocus || overlay)) {
      const title = layoutTarget(root, 'panel-title');
      if (title) return title;
    }
    return returnTarget(samePanel ? detailReturnFocus : previousReturn.current);
  };
  return { list, detail, heading, onFocusCapture, resolveLayout };
}
