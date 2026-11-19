import { useLayoutEffect, useRef } from 'react';
import type { FocusEvent } from 'react';
import { focusReady, focusVisible } from './ScreenRegion';

export function usePanelFocus(id: string | undefined, returnFocus?: () => HTMLElement | null) {
  const list = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (id && !heading.current?.contains(document.activeElement)) focusVisible(heading.current);
  }, [id]);
  const returnTarget = () => {
    if (focusReady(opener.current)) return opener.current;
    const replacement = returnFocus?.();
    if (focusReady(replacement)) return replacement;
    return list.current?.querySelector<HTMLElement>('[role=grid],.table-scroll') ?? list.current;
  };
  const onFocusCapture = (event: FocusEvent<HTMLDivElement>) => {
    if (event.target instanceof HTMLElement) opener.current = event.target;
  };
  return { list, heading, onFocusCapture, returnTarget };
}
