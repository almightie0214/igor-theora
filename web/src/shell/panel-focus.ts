import { useEffectEvent, useLayoutEffect, useRef } from 'react';
import type { FocusEvent } from 'react';
import { focusVisible } from './ScreenRegion';

export function usePanelFocus(id: string | undefined, returnFocus?: () => HTMLElement | null) {
  const list = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const restore = useEffectEvent(() => {
    if (!opener.current) return;
    if (!focusVisible(opener.current) && !focusVisible(returnFocus?.())) {
      focusVisible(list.current?.querySelector<HTMLElement>('[role=grid],.table-scroll') ?? list.current);
    }
    opener.current = null;
  });
  useLayoutEffect(() => {
    if (id) focusVisible(heading.current);
    else restore();
  }, [id]);
  const onFocusCapture = (event: FocusEvent<HTMLDivElement>) => {
    if (event.target instanceof HTMLElement) opener.current = event.target;
  };
  return { list, heading, onFocusCapture };
}
